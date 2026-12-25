package main

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/data_health_page"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/reconcile"
	"github.com/andrewrong/optdesk/internal/runner/sched"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
	"github.com/andrewrong/optdesk/internal/store/observation"
)

// Design: docs/design/auto-catch-up.md (R-optdesk-88): the store decides which keys are missing.

// The retry timing of a gap that stays open after a finished request.
const (
	catchUpBackoffFirst = 30 * time.Minute
	catchUpBackoffCap   = 6 * time.Hour
	// gapNotBackfillable is the reason of the job gap of a today-only key on a past day.
	gapNotBackfillable = "not_backfillable"
	// sessionLookback bounds the walk back to the last session that has ended.
	sessionLookback = 14
)

// contractPass is what the catch-up pass reads for the datasets that have a contract: the contracts, the store the
// stored rows come from, the ledger the not_backfillable gaps are written to and the session calendar.
type contractPass struct {
	contracts []completeness.Contract
	// calendars is the session calendar id of each contract, by index; a contract with no entry is on calUS.
	calendars      []string
	obs            observation.Store
	gaps           store.SchedulerLedger
	sessions       clock.Calendar
	permanentEvery time.Duration
	// scanLedger keeps the time of the last finished weekly scan; nil leaves the weekly scan off.
	scanLedger scanLedger
	// scanParallel is the number of workers of the weekly scan (1 to 4; below 1 is read as 1).
	scanParallel int
	// scanLimit is the most requests one round of the weekly scan makes; 0 is catchUpCap.
	scanLimit int
	// scanWeekday is the day of the week the scan runs on, in the market zone; the zero value is Sunday.
	scanWeekday time.Weekday
}

// setContractPass turns on the store-driven pass for the datasets of the contracts.
func (h *consoleHost) setContractPass(p contractPass) {
	h.mu.Lock()
	h.cp = &p
	h.mu.Unlock()
}

func (h *consoleHost) contractPassOf() *contractPass {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.cp
}

// hasContract reports whether the pass reads the dataset from the store.
func (p *contractPass) hasContract(dataset string) bool {
	if p == nil {
		return false
	}
	return slices.ContainsFunc(p.contracts, func(c completeness.Contract) bool { return c.Dataset == dataset })
}

// catchUpContract requests the missing keys of one contract dataset: for each job of the dataset, the days whose
// key has no valid value, minus those still waiting out their backoff; a today-only key of a past day is recorded
// as a not_backfillable gap instead. It returns what it requested, and stops at limit.
func (h *consoleHost) catchUpContract(ctx context.Context, p *contractPass, ds string, rows []jobrequest.Row, today contracts.Day,
	limit int, n *catchUpCounts) (int, error) {
	gaps, ok, err := h.contractGaps(ctx, p, ds, today)
	if err != nil || !ok {
		return 0, err
	}
	requested, _, err := h.requestGaps(ctx, p, ds, gaps, rows, today, limit, n)
	return requested, err
}

// contractGaps reads the gaps of the dataset as the store has them at the last ended session, and records the
// not_backfillable gaps of a present-only dataset. ok is false when no session has ended.
func (h *consoleHost) contractGaps(ctx context.Context, p *contractPass, ds string, today contracts.Day) ([]completeness.Gap, bool, error) {
	gaps, ok, err := p.gapsOf(ctx, ds, h.clk.Now().UTC(), today)
	if err != nil || !ok {
		return nil, false, err
	}
	if p.presentOnly(ds) {
		if err := p.recordNotBackfillable(ctx, pastGaps(gaps, today)); err != nil {
			return nil, false, err
		}
	}
	return gaps, true, nil
}

// requestGaps requests the days of gaps for each job of the dataset. cut is true when it stopped at limit with a
// day left to request.
func (h *consoleHost) requestGaps(ctx context.Context, p *contractPass, ds string, gaps []completeness.Gap, rows []jobrequest.Row,
	today contracts.Day, limit int, n *catchUpCounts) (requested int, cut bool, err error) {
	now := h.clk.Now().UTC()
	only := p.presentOnly(ds)
	missing := 0
	defer func() { sched.LogCatchup(h.log, ds, missing, requested, max(missing-requested, 0)) }()
	for _, job := range repairJobsOf(ds) {
		jobGaps := p.gapsOfCalendar(ds, job.Calendar, gaps)
		days := gapDaysOf(&job, jobGaps, only, today)
		missing += len(days)
		skipped, budget := 0, limit-requested
		send, _ := sched.CatchupPlan(days, func(day string) bool {
			if p.due(rows, job.ID, day, now) {
				return true
			}
			n.skippedToday++
			skipped++
			return false
		}, budget)
		for _, day := range send {
			res, err := ctxPoster{h.post}.Enqueue(ctx, jobrequest.Request{JobID: job.ID, Day: day, Subjects: gapKeysOf(jobGaps, day)})
			if err != nil {
				return requested, false, err
			}
			switch res.Outcome {
			case jobrequest.EnqueueCreated:
				requested++
			case jobrequest.EnqueueExisting, jobrequest.EnqueueWithdrawing:
			case jobrequest.EnqueueBusy:
				return requested, false, errRepairUnavailable
			default:
				return requested, false, errRepairUnavailable
			}
		}
		if len(send) >= budget && len(send)+skipped < len(days) {
			return requested, true, nil
		}
	}
	return requested, false, nil
}

// lastEnded is the newest day whose session of calendar cal has ended at now: today when its session is over, else the session
// before. It is "" when the calendar has no session in the lookback.
func (p *contractPass) lastEnded(ctx context.Context, cal string, now time.Time, today contracts.Day) (contracts.Day, error) {
	t, err := time.Parse(time.DateOnly, string(today))
	if err != nil {
		return "", err
	}
	for i := range sessionLookback {
		day := contracts.Day(t.AddDate(0, 0, -i).Format(time.DateOnly))
		s, err := p.sessions.Session(ctx, cal, day)
		if err != nil {
			return "", fmt.Errorf("session of %s: %w", day, err)
		}
		if s.IsSession && !now.Before(s.CloseAt) {
			return day, nil
		}
	}
	return "", nil
}

// calendarOf is the session calendar of the i-th contract: the one recorded for it, else calUS.
func (p *contractPass) calendarOf(i int) string {
	if i < len(p.calendars) && p.calendars[i] != "" {
		return p.calendars[i]
	}
	return calUS
}

// gapsOfCalendar keeps the gaps of the contracts of ds that are on calendar: a job instance of a market is asked for
// the gaps of its own market only. A job with no calendar keeps every gap.
func (p *contractPass) gapsOfCalendar(ds, calendar string, gaps []completeness.Gap) []completeness.Gap {
	if calendar == "" {
		return gaps
	}
	return slices.DeleteFunc(slices.Clone(gaps), func(g completeness.Gap) bool {
		for i, c := range p.contracts {
			if c.Dataset != ds {
				continue
			}
			if slices.ContainsFunc(c.Expected.Subjects, func(s completeness.Subject) bool { return s.ID == g.Key.Subject }) {
				return p.calendarOf(i) != calendar
			}
		}
		return false
	})
}

// gapsOf is the gaps of every contract of the dataset, each up to the last session of its own calendar that has
// ended at now, as the store has them. ok is false when no contract of the dataset has an ended session.
func (p *contractPass) gapsOf(ctx context.Context, ds string, now time.Time, today contracts.Day) (out []completeness.Gap, ok bool, err error) {
	for i, c := range p.contracts {
		if c.Dataset != ds {
			continue
		}
		last, err := p.lastEnded(ctx, p.calendarOf(i), now, today)
		if err != nil {
			return nil, false, err
		}
		if last == "" {
			continue
		}
		ok = true
		asOf := completeness.ObservationDay(last)
		stored, err := p.obs.View(ctx, ds, "", c.Expected.Start, asOf)
		if err != nil {
			return nil, false, fmt.Errorf("read %s: %w", ds, err)
		}
		out = append(out, completeness.Gaps(c, asOf, stored)...)
	}
	return out, ok, nil
}

// presentOnly reports whether a contract of the dataset gives only the present: a past key of it cannot be fetched.
func (p *contractPass) presentOnly(ds string) bool {
	return slices.ContainsFunc(p.contracts, func(c completeness.Contract) bool { return c.Dataset == ds && !c.Fetch.Backfillable })
}

// pastGaps are the requestable gaps of a day before today.
func pastGaps(gaps []completeness.Gap, today contracts.Day) []completeness.Gap {
	return slices.DeleteFunc(slices.Clone(gaps), func(g completeness.Gap) bool {
		return !g.Requestable() || g.Key.Day >= completeness.ObservationDay(today)
	})
}

// gapDaysOf is the days, oldest first, to request of job: the days of the requestable gaps. For a dataset that
// gives only the present it is today's alone, and only for a job that runs today alone.
func gapDaysOf(job *data_health_page.Job, gaps []completeness.Gap, presentOnly bool, today contracts.Day) []string {
	var days []string
	for _, g := range gaps {
		d := string(g.Key.Day)
		if !g.Requestable() || slices.Contains(days, d) {
			continue
		}
		if presentOnly && (d != string(today) || job.Kind != data_health_page.KindTodayOnly) {
			continue
		}
		days = append(days, d)
	}
	slices.Sort(days)
	return days
}

// recordNotBackfillable writes one not_backfillable job gap per dataset and day of the past keys. PutGap is
// idempotent for an open record of the same dataset and day, so a repeated pass leaves one record.
func (p *contractPass) recordNotBackfillable(ctx context.Context, past []completeness.Gap) error {
	if p.gaps == nil {
		return nil
	}
	seen := map[string]bool{}
	for _, g := range past {
		id := g.Key.Dataset + "|" + string(g.Key.Day)
		if seen[id] {
			continue
		}
		seen[id] = true
		if err := p.gaps.PutGap(ctx, store.Gap{DatasetID: g.Key.Dataset, Day: contracts.Day(g.Key.Day), Reason: gapNotBackfillable}); err != nil {
			return fmt.Errorf("record gap of %s: %w", g.Key.Dataset, err)
		}
	}
	return nil
}

// due says whether a request of (job, day) may be made now: none is open, and the wait after the last finished one
// has passed. The wait is 30 minutes doubling per earlier request up to six hours, or permanentEvery when the last
// request ended with a permanent error. rows are the recent requests, newest first.
func (p *contractPass) due(rows []jobrequest.Row, job, day string, now time.Time) bool {
	var last *jobrequest.Row
	count := 0
	for i := range rows {
		r := &rows[i]
		if r.Request.JobID != job || r.Request.Day != day || r.Request.Force {
			continue
		}
		if r.State == jobrequest.StateQueued || r.State == jobrequest.StateRunning {
			return false
		}
		if last == nil {
			last = r
		}
		count++
	}
	if last == nil {
		return true
	}
	at := last.FinishedAt
	if at.IsZero() {
		at = last.RequestedAt
	}
	return !now.Before(at.Add(p.waitAfter(last, count)))
}

// gapKeysOf is the subjects of the requestable gaps of day.
func gapKeysOf(gaps []completeness.Gap, day string) []string {
	var keys []string
	for _, g := range gaps {
		if g.Requestable() && string(g.Key.Day) == day && !slices.Contains(keys, g.Key.Subject) {
			keys = append(keys, g.Key.Subject)
		}
	}
	slices.Sort(keys)
	return keys
}

// unchangedGap says whether (job, day) was already asked for exactly these gap keys and is still inside the wait after
// that request: the last finished request is done and the keys it ran (the lines that are not already present) are the
// keys now missing. A request with no key lines proves nothing and is not unchanged. A gap key that is new, or one
// that is still open after the wait, is asked for again. rows are the recent requests, newest first.
func (p *contractPass) unchangedGap(rows []jobrequest.Row, job, day string, keys []string, now time.Time) bool {
	if p.due(rows, job, day, now) {
		return false
	}
	for i := range rows {
		r := &rows[i]
		if r.Request.JobID != job || r.Request.Day != day || r.Request.Force {
			continue
		}
		if r.State == jobrequest.StateQueued || r.State == jobrequest.StateRunning {
			continue
		}
		return r.State == jobrequest.StateDone && slices.Equal(ranKeys(r.Lines), keys)
	}
	return false
}

// ranKeys is the sorted subjects of the lines of a request that asked for a key: the lines of a key that was already
// present, or only re-run, are not.
func ranKeys(lines []jobrequest.KeyLine) []string {
	var keys []string
	for _, l := range lines {
		if l.Group == runner.GroupAlreadyPresent || l.Group == runner.GroupRerun || slices.Contains(keys, l.Subject) {
			continue
		}
		keys = append(keys, l.Subject)
	}
	slices.Sort(keys)
	return keys
}

func (p *contractPass) waitAfter(last *jobrequest.Row, count int) time.Duration {
	for _, l := range last.Lines {
		if l.ErrorCode == string(contracts.Permanent) || l.ErrorCode == reconcile.FaultCode {
			return p.permanentEvery
		}
	}
	w := catchUpBackoffFirst
	for i := 1; i < count && w < catchUpBackoffCap; i++ {
		w *= 2
	}
	return min(w, catchUpBackoffCap)
}
