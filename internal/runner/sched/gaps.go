package sched

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/shared"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/jonboulle/clockwork"
)

// The gap kinds and the run reasons the syncer reads (Decisions 7, 8 and 9 of docs/design/scheduler.md). The
// reasons are the fixed strings the reconciler writes.
const (
	gapExpired         = "expired"
	gapPartial         = "partial"
	gapCrashedRepeated = "crashed_repeatedly"
	gapPreflightFailed = "preflight_failed"
	// gapWindowPassed and gapOutage are the reasons of a key the runner ended unfillable; they are also the gap kinds.
	gapWindowPassed     = "window_passed"
	gapOutage           = "outage"
	reasonCrashed       = "crashed"
	reasonAbandonedStop = "abandoned_stop"
	reasonEmptyBefore   = "empty_before_close"
	// reasonConsoleStop is the reason of a key cut by a console stop; no reader counts it.
	reasonConsoleStop = "console_stop"
	// reasonOrderedStop is the reason of a run cut by an ordered stop of the process; no reader counts it.
	reasonOrderedStop = "ordered_stop"
	crashBrake        = 3
)

// gapRank orders the kinds of key gaps of one dataset and day, which share one record: the worst wins.
var gapRank = map[string]int{gapWindowPassed: 1, gapOutage: 1, gapExpired: 2, gapPartial: 3, gapCrashedRepeated: 4}

type gapSyncer struct {
	ops   store.OpsLedger
	sched store.SchedulerLedger
	clk   clockwork.Clock
	// reader, when set, tells from the store which keys hold a valid value (WithGapReader).
	reader shared.GapReader
	// final, when set, says which datasets cannot be filled for a past day (WithFinalDatasets).
	final func(datasetID string) bool
	// checked is the UTC date on which the gaps of other days were last rechecked. Only Sync touches it, and the
	// ticker calls Sync from one goroutine.
	checked string
	// paused is the left-out reason that writes no job gap (WithPausedReason).
	paused string
	// ledger, when set, says which datasets the work ledger keeps (WithLedgerDatasets).
	ledger func(datasetID string) bool
}

// gapNotBackfillable is the reason of a gap of a today-only dataset on a past day: it is recorded, never requested,
// and the syncer closes it when the store holds a valid value of the day, whichever source wrote it.
const gapNotBackfillable = "not_backfillable"

// WithGapReader makes a gap syncer built by this package read the store: a key with a valid value counts as present
// (a value another source brought fills a key the run did not), and a not_backfillable gap stays open until every key
// of its dataset and day is filled. Any other value, and a nil reader, leave it unchanged.
func WithGapReader(s any, r shared.GapReader) {
	if g, ok := s.(*gapSyncer); ok && r != nil {
		g.reader = r
	}
}

// WithFinalDatasets tells a gap syncer built by this package which datasets cannot be filled for a past day. A nil
// func, or any other value, leaves it unchanged.
func WithFinalDatasets(s any, final func(datasetID string) bool) {
	if g, ok := s.(*gapSyncer); ok && final != nil {
		g.final = final
	}
}

// WithLedgerDatasets tells a gap syncer built by this package which datasets the work ledger keeps: it judges none of
// their keys expired or missing, so it opens no gap for them. A nil func, or any other value, leaves it unchanged.
func WithLedgerDatasets(s any, kept func(datasetID string) bool) {
	if g, ok := s.(*gapSyncer); ok && kept != nil {
		g.ledger = kept
	}
}

// NewGapSyncer returns the writing side of Decision 9. Sync reads the runs and present marks of a day
// through ops and writes and clears gaps through sched; clk is compared with Window.CloseAt for a key
// still missing at its close. The type is runner.GapSyncer.
func NewGapSyncer(ops store.OpsLedger, sched store.SchedulerLedger, clk clockwork.Clock) runner.GapSyncer {
	return &gapSyncer{ops: ops, sched: sched, clk: clk}
}

// Sync makes the open gaps of day match the ledger: the key gaps of the Close table (one record per dataset
// and day, the worst kind of its keys), and one preflight_failed gap, on today,
// per job of disabled that is not paused. A key gap of day
// that no longer holds is cleared, as is the job gap of any day of a job not in disabled; one already open with
// the same kind is not written again. On the first call of the process
// and then once per UTC day it also clears the expired gaps of other days whose keys were filled since
// (clearRecovered).
func (g *gapSyncer) Sync(ctx context.Context, day contracts.Day, disabled map[string]string) error {
	runs, err := g.ops.Runs(ctx, day)
	if err != nil {
		return err
	}
	present, err := g.ops.Present(ctx, day)
	if err != nil {
		return err
	}
	status, err := g.sched.Status(ctx)
	if err != nil {
		return err
	}
	want, err := g.wantedGaps(ctx, day, runs, present, status.Gaps)
	if err != nil {
		return err
	}
	if err := g.apply(ctx, day, want, disabled, status.Gaps); err != nil {
		return err
	}
	today := g.clk.Now().UTC().Format(time.DateOnly)
	if g.checked == today {
		return nil
	}
	if err := g.clearRecovered(ctx, day, contracts.Day(today), status.Gaps); err != nil {
		return err
	}
	g.checked = today
	return nil
}

// clearRecovered clears the open expired key gaps of days other than day that no longer hold because a key which
// ended retryable is present now. A run of a later day can fill such a key when the cursor is long past its day, so
// no Sync of that day would come. It writes no gap, and leaves a gap of a dataset with no such key as it is. The gaps
// of one day are checked together, so that the day is read once however many datasets it has. The gap of a final dataset
// (WithFinalDatasets) of a day before today stays as history and its day is not read for it.
func (g *gapSyncer) clearRecovered(ctx context.Context, day, today contracts.Day, open []store.Gap) error {
	var days []contracts.Day
	datasets := map[contracts.Day][]string{}
	for _, o := range open {
		if o.Day == day || o.JobID != "" || o.Reason != gapExpired {
			continue
		}
		if g.final != nil && o.Day < today && g.final(o.DatasetID) {
			continue
		}
		if _, ok := datasets[o.Day]; !ok {
			days = append(days, o.Day)
		}
		datasets[o.Day] = append(datasets[o.Day], o.DatasetID)
	}
	for _, d := range days {
		recovered, err := g.recovered(ctx, d, datasets[d], open)
		if err != nil {
			return fmt.Errorf("recheck gaps of %s: %w", d, err)
		}
		for _, id := range recovered {
			if err := g.sched.ClearGap(ctx, store.Gap{DatasetID: id, Day: d}); err != nil {
				return err
			}
		}
	}
	return nil
}

// recovered returns the datasets among those of day's gaps of which a key that ended retryable is present now and no
// key needs a gap.
func (g *gapSyncer) recovered(
	ctx context.Context, day contracts.Day, datasets []string, open []store.Gap,
) ([]string, error) {
	runs, err := g.ops.Runs(ctx, day)
	if err != nil {
		return nil, err
	}
	retryable := func(r store.Run) bool { return r.ErrorCode == string(contracts.Retryable) }
	if !slices.ContainsFunc(runs, func(r store.Run) bool {
		return retryable(r) && slices.Contains(datasets, r.Key.DatasetID)
	}) {
		return nil, nil
	}
	present, err := g.ops.Present(ctx, day)
	if err != nil {
		return nil, err
	}
	filled := map[string]bool{}
	for _, r := range runs {
		if retryable(r) && present[r.Key] == store.StatusPresent {
			filled[r.Key.DatasetID] = true
		}
	}
	candidates := slices.DeleteFunc(slices.Clone(datasets), func(id string) bool { return !filled[id] })
	if len(candidates) == 0 {
		return nil, nil
	}
	want, err := g.wantedGaps(ctx, day, runs, present, open)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(candidates, func(id string) bool { _, held := want[id]; return held }), nil
}

var _ runner.NewKeyGapSyncerFunc = NewKeyGapSyncer

// NewKeyGapSyncer returns the key-gap-only side of Decision 4 of docs/design/backfill-any-day.md. The type is
// runner.KeyGapSyncer.
func NewKeyGapSyncer(ops store.OpsLedger, sched store.SchedulerLedger, clk clockwork.Clock) runner.KeyGapSyncer {
	return &gapSyncer{ops: ops, sched: sched, clk: clk}
}

// SyncKeys recomputes only the key gaps of day, as Sync does, and leaves the job-level preflight_failed gaps
// alone.
func (g *gapSyncer) SyncKeys(ctx context.Context, day contracts.Day) error {
	runs, err := g.ops.Runs(ctx, day)
	if err != nil {
		return err
	}
	present, err := g.ops.Present(ctx, day)
	if err != nil {
		return err
	}
	status, err := g.sched.Status(ctx)
	if err != nil {
		return err
	}
	want, err := g.wantedGaps(ctx, day, runs, present, status.Gaps)
	if err != nil {
		return err
	}
	return g.applyKeys(ctx, day, want, status.Gaps)
}

// wantedGaps is keyGaps over the marks the store corrects, plus the not_backfillable gaps of day that still hold.
func (g *gapSyncer) wantedGaps(
	ctx context.Context, day contracts.Day, runs []store.Run, present map[contracts.ExpectedKey]store.PresentStatus, open []store.Gap,
) (map[string]string, error) {
	if g.reader == nil {
		return g.keyGaps(ctx, day, runs, present)
	}
	states, err := g.reader.KeyStates(ctx, day)
	if err != nil {
		return nil, fmt.Errorf("read gaps of %s: %w", day, err)
	}
	marks := maps.Clone(present)
	if marks == nil {
		marks = map[contracts.ExpectedKey]store.PresentStatus{}
	}
	for k, st := range states {
		if st == shared.KeyFilled {
			marks[k] = store.StatusPresent
		}
	}
	for _, r := range runs {
		if _, contracted := states[r.Key]; !contracted && datasetFilled(states, r.Key.DatasetID) {
			marks[r.Key] = store.StatusPresent
		}
	}
	want, err := g.keyGaps(ctx, day, runs, marks)
	if err != nil {
		return nil, err
	}
	for _, o := range open {
		if o.Day != day || o.JobID != "" || o.Reason != gapNotBackfillable {
			continue
		}
		if _, ok := want[o.DatasetID]; !ok && datasetUnfilled(states, o.DatasetID) {
			want[o.DatasetID] = gapNotBackfillable
		}
	}
	return want, nil
}

// datasetFilled reports whether the store holds a valid value for every contract key of the dataset on the day, and
// the dataset has one. A key the contract does not name (an intraday slot of obs.fx_rate) is then no gap of that day:
// the day's value is there, so a failed slot does not keep the dataset gapped.
func datasetFilled(states map[contracts.ExpectedKey]shared.KeyState, dataset string) bool {
	found := false
	for k, st := range states {
		if k.DatasetID != dataset {
			continue
		}
		if st != shared.KeyFilled {
			return false
		}
		found = true
	}
	return found
}

// datasetUnfilled reports whether the store still lacks a key of the dataset on the day.
func datasetUnfilled(states map[contracts.ExpectedKey]shared.KeyState, dataset string) bool {
	for k, st := range states {
		if k.DatasetID == dataset && st != shared.KeyFilled {
			return true
		}
	}
	return false
}

// keyGaps returns the kind of the gap of each dataset that needs one.
func (g *gapSyncer) keyGaps(
	ctx context.Context, day contracts.Day, runs []store.Run, present map[contracts.ExpectedKey]store.PresentStatus,
) (map[string]string, error) {
	byKey := map[contracts.ExpectedKey][]store.Run{}
	var keys []contracts.ExpectedKey
	for _, r := range runs {
		if _, ok := byKey[r.Key]; !ok {
			keys = append(keys, r.Key)
		}
		byKey[r.Key] = append(byKey[r.Key], r)
	}
	closeAt := map[string]closeInfo{}
	want := map[string]string{}
	for _, k := range keys {
		if g.ledger != nil && g.ledger(k.DatasetID) {
			continue
		}
		ci, ok := closeAt[k.DatasetID]
		if !ok {
			var err error
			if ci, err = g.window(ctx, k.DatasetID, day); err != nil {
				return nil, err
			}
			closeAt[k.DatasetID] = ci
		}
		kind := g.keyKind(byKey[k], present[k], ci.closed)
		if gapRank[kind] > gapRank[want[k.DatasetID]] {
			want[k.DatasetID] = kind
		}
	}
	return want, nil
}

type closeInfo struct{ closed bool }

// window reports whether the window of datasetID has closed at the clock; a dataset with no window never closes.
func (g *gapSyncer) window(ctx context.Context, datasetID string, day contracts.Day) (closeInfo, error) {
	w, err := g.ops.Window(ctx, datasetID, day)
	if err != nil {
		var te contracts.TypedError
		if errors.As(err, &te) && te.Kind() == contracts.NoValue {
			return closeInfo{}, nil
		}
		return closeInfo{}, err
	}
	return closeInfo{closed: !w.CloseAt.IsZero() && !g.clk.Now().Before(w.CloseAt)}, nil
}

// keyKind is the gap kind of one key from its runs and mark, or "" for none. The runs are in order. A key
// that is present has none. A missing key gets the kind of the first row of the Close table that matches,
// the brake (row 1) before the close as well; a key already no_value keeps the kind its runner-written
// reason names, and a no_value with any other reason has none.
func (g *gapSyncer) keyKind(runs []store.Run, mark store.PresentStatus, closed bool) string {
	if k := unfillableKind(mark, runs); k != "" {
		return k
	}
	return g.closeKind(runs, mark, closed)
}

// closeKind is keyKind by the rows of the Close table.
func (g *gapSyncer) closeKind(runs []store.Run, mark store.PresentStatus, closed bool) string {
	if mark == store.StatusPresent {
		return ""
	}
	runs = dropConsoleStop(runs)
	now := g.clk.Now()
	crashes, latest, running := 0, -1, false
	proof, expired, retryableLast := false, false, false
	for i, r := range runs {
		retryableLast = false
		switch {
		case r.Status == store.RunRunning:
			if r.LeaseUntil.Before(now) { // a lapsed lease is a crash, as the reconciler counts it
				crashes++
			} else {
				running = true
			}
		case r.ReasonCode == gapCrashedRepeated:
			proof = true
		case r.ReasonCode == reasonCrashed || r.ReasonCode == reasonAbandonedStop:
			crashes++
		case r.ReasonCode == reasonEmptyBefore:
		case r.Status == store.RunDone && r.ErrorCode == string(contracts.Retryable):
			retryableLast = true
			expired = expired || closedByRunner(r.ReasonCode)
		case r.Status == store.RunDone && r.ErrorCode == "":
			latest = i // a verdict run: it decides expired, so a later one resets it
			expired = closedByRunner(r.ReasonCode)
		default:
			latest = i
			expired = expired || closedByRunner(r.ReasonCode)
		}
	}
	if proof || crashes >= crashBrake {
		return gapCrashedRepeated
	}
	if mark == store.StatusNoValue {
		return runnerKind(expired, latest, retryableLast, runs)
	}
	if !closed || running {
		return ""
	}
	return runnerKind(true, latest, retryableLast, runs)
}

// closedByRunner reports whether code is a reason the reconciler writes when it closes an unfinished key: expired
// (no usable row) or partial (some usable rows).
func closedByRunner(code string) bool { return code == gapExpired || code == gapPartial }

// dropConsoleStop is runs without the console_stop and ordered_stop ones: such a run is no run for a reader, so it hides no
// earlier one.
func dropConsoleStop(runs []store.Run) []store.Run {
	out := make([]store.Run, 0, len(runs))
	for _, r := range runs {
		if r.ReasonCode != reasonConsoleStop && r.ReasonCode != reasonOrderedStop {
			out = append(out, r)
		}
	}
	return out
}

func isUnfillable(code string) bool { return code == gapWindowPassed || code == gapOutage }

// unfillableKind is the reason of the newest run of a no_value key when it is an unfillable one, else "": a later
// run of the job is a verdict and supersedes it.
func unfillableKind(mark store.PresentStatus, runs []store.Run) string {
	runs = dropConsoleStop(runs)
	if mark != store.StatusNoValue || len(runs) == 0 || !isUnfillable(runs[len(runs)-1].ReasonCode) {
		return ""
	}
	return runs[len(runs)-1].ReasonCode
}

// runnerKind picks row 2, 3 or 4 of the Close table; it is "" unless ok, which for a no_value key means
// the runner wrote the reason expired.
func runnerKind(ok bool, latest int, retryableLast bool, runs []store.Run) string {
	switch {
	case !ok:
		return ""
	case latest >= 0 && runs[latest].Status == store.RunPartial:
		return gapPartial
	case retryableLast, latest >= 0:
		return gapExpired
	}
	return ""
}

// applyKeys writes the wanted key gaps that are not open with the same kind and clears the open key gaps of day
// that no longer hold; it does not touch the job-level gaps.
func (g *gapSyncer) applyKeys(ctx context.Context, day contracts.Day, want map[string]string, open []store.Gap) error {
	have := map[string]string{}
	var stale []store.Gap
	for _, o := range open {
		if o.Day != day || o.JobID != "" {
			continue
		}
		have[o.DatasetID] = o.Reason
		if _, ok := want[o.DatasetID]; !ok {
			stale = append(stale, o)
		}
	}
	for _, id := range sortedKeys(want) {
		if have[id] != want[id] {
			if err := g.sched.PutGap(ctx, store.Gap{DatasetID: id, Day: day, Reason: want[id]}); err != nil {
				return err
			}
		}
	}
	for _, s := range stale {
		if err := g.sched.ClearGap(ctx, store.Gap{DatasetID: s.DatasetID, Day: day}); err != nil {
			return err
		}
	}
	return nil
}

// apply writes the wanted gaps that are not open with the same kind, clears the open key gaps of day that
// no longer hold and the job gaps of every day of the jobs that are back.
func (g *gapSyncer) apply(
	ctx context.Context, day contracts.Day, want, disabled map[string]string, open []store.Gap,
) error {
	have := map[[2]string]string{} // job, dataset -> reason of the open gap of day
	var stale []store.Gap
	for _, o := range open {
		if o.Day != day {
			continue
		}
		have[[2]string{o.JobID, o.DatasetID}] = o.Reason
		if o.JobID == "" {
			if _, ok := want[o.DatasetID]; !ok {
				stale = append(stale, o)
			}
		}
	}
	for _, id := range sortedKeys(want) {
		if have[[2]string{"", id}] != want[id] {
			if err := g.sched.PutGap(ctx, store.Gap{DatasetID: id, Day: day, Reason: want[id]}); err != nil {
				return err
			}
		}
	}
	if err := g.putJobGaps(ctx, disabled, open); err != nil {
		return err
	}
	for _, s := range stale {
		if err := g.sched.ClearGap(ctx, store.Gap{DatasetID: s.DatasetID, Day: day}); err != nil {
			return err
		}
	}
	return g.clearJobGaps(ctx, disabled, open)
}

// putJobGaps writes one preflight_failed gap, on today, for each job of disabled that is not paused and has no open
// one of any day.
func (g *gapSyncer) putJobGaps(ctx context.Context, disabled map[string]string, open []store.Gap) error {
	said := map[string]bool{}
	for _, o := range open {
		if o.JobID != "" && o.DatasetID == "" {
			said[o.JobID] = true
		}
	}
	today := contracts.Day(g.clk.Now().UTC().Format(time.DateOnly))
	for _, id := range sortedKeys(disabled) {
		if said[id] || isPaused(g.paused, disabled[id]) {
			continue
		}
		if err := g.sched.PutGap(ctx, store.Gap{JobID: id, Day: today, Reason: gapPreflightFailed}); err != nil {
			return err
		}
	}
	return nil
}

// clearJobGaps clears the open preflight_failed gaps, of every day, of the jobs that are not in disabled.
func (g *gapSyncer) clearJobGaps(ctx context.Context, disabled map[string]string, open []store.Gap) error {
	for _, o := range open {
		if o.JobID == "" || o.DatasetID != "" {
			continue
		}
		if _, ok := disabled[o.JobID]; ok {
			continue
		}
		if err := g.sched.ClearGap(ctx, store.Gap{JobID: o.JobID, Day: o.Day}); err != nil {
			return err
		}
	}
	return nil
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
