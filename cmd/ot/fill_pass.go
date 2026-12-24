package main

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/fillprogress"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
	"github.com/andrewrong/optdesk/internal/store/observation"
)

// Design: R-optdesk-388, docs/contracts/store/fillprogress.md. The fill pass keeps the daily bars and exchange rates
// complete from the progress rows: it looks only at the days after the progress of a subject, asks for a run of
// missing days with one request of its last day (the bars and fx jobs pull back to the newest day stored before it),
// and calls Plan again when the request has ended.

const (
	// fillLag is how long after a close the day of the session is due.
	fillLag = 3 * time.Hour
	// fillLookback bounds the walk to the last due session and to the next one, in calendar days.
	fillLookback = 16
	// fillEpoch is before any stored row.
	fillEpoch = contracts.Day("1900-01-01")
	// fillCap is the most requests one pass makes; the rest follow catchUpEvery later.
	fillCap = 40
)

// fillSpan is the most calendar days one request of the dataset's job reaches back: backfill_days of
// barsrefresh/job.toml and fill_lookback_days of fxrefresh/job.toml. A longer range is cut into pieces of this size.
var fillSpan = map[string]int{barsDataset: 400, fxDataset: 14}

// fillSet is the subjects of one dataset on one session calendar.
type fillSet struct {
	dataset  string
	calendar string
	subjects []string
	from     contracts.Day // the start of the contracts; see force
}

// fillRequest is a request the pass waits for: the ranges it asked, by subject.
type fillRequest struct {
	set   fillSet
	asked map[string][]fillprogress.Range
}

// fillPass is the state of the incremental filling.
type fillPass struct {
	store fillprogress.Store
	obs   observation.Store
	cal   clock.Calendar
	sets  []fillSet

	// run serializes the pass and the end of a request: a request can end while a pass runs.
	run     sync.Mutex
	pending map[int64]fillRequest // by request id; guarded by run

	mu     sync.Mutex
	nextAt time.Time // when the next pass is due, zero at the start of the process; guarded by mu
}

// due reports whether a pass is due at now.
func (p *fillPass) due(now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return !now.Before(p.nextAt)
}

// wakeAt brings the next pass forward to at.
func (p *fillPass) wakeAt(at time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if at.Before(p.nextAt) {
		p.nextAt = at
	}
}

func (p *fillPass) setNext(at time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.nextAt = at
}

func newFillPass(store fillprogress.Store, obs observation.Store, cal clock.Calendar, sets []fillSet) *fillPass {
	return &fillPass{store: store, obs: obs, cal: cal, sets: sets, pending: map[int64]fillRequest{}}
}

// setFillPass turns the fill pass on.
func (h *consoleHost) setFillPass(p *fillPass) {
	h.mu.Lock()
	h.fill = p
	h.mu.Unlock()
}

func (h *consoleHost) fillPassOf() *fillPass {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.fill
}

// fillTurn runs the fill pass when it is due.
func (h *consoleHost) fillTurn(ctx context.Context) {
	p := h.fillPassOf()
	if p == nil || h.post == nil || !p.due(h.clk.Now()) {
		return
	}
	ctx, cancel := clockTimeout(ctx, h.clk, catchUpTimeout)
	defer cancel()
	p.run.Lock()
	defer p.run.Unlock()
	next, err := h.runFill(ctx, p)
	if err != nil {
		h.fillWarn("fill pass stopped", err)
		next = h.clk.Now().Add(catchUpEvery)
	}
	p.setNext(next)
}

func (h *consoleHost) fillWarn(msg string, err error) {
	if h.log != nil {
		h.log.Warn(msg, "component", "ot", "class", errorClass(err), "err", causeText(err))
	}
}

// fillWant is one request a pass wants to make: one job and day, for the ranges of the subjects that end on it.
type fillWant struct {
	set   fillSet
	job   string
	day   contracts.Day
	asked map[string][]fillprogress.Range
}

// runFill reads the progress and the days after it, stores what Plan says and requests the ranges. It returns when
// the next pass is due: fillLag after the next close of any market, at the first end of a backoff before it, or
// catchUpEvery later when requests are left.
func (h *consoleHost) runFill(ctx context.Context, p *fillPass) (time.Time, error) {
	now := h.clk.Now().UTC()
	var wake time.Time
	var wants []fillWant
	for _, set := range p.sets {
		closed, err := p.nextClose(ctx, set.calendar, now)
		if err != nil {
			return wake, err
		}
		wake = earliest(wake, closed)
		due, err := p.dueDay(ctx, set.calendar, now)
		if err != nil {
			return wake, err
		}
		if due == "" {
			continue
		}
		state, err := p.load(ctx, set, set.subjects, due)
		if err != nil {
			return wake, err
		}
		var changed []fillprogress.Progress
		byDay := map[contracts.Day]map[string][]fillprogress.Range{}
		for _, subject := range set.subjects {
			next, ranges := fillprogress.Plan(state.rows[subject], state.expected(subject), state.valued[subject], now)
			changed = append(changed, next)
			wake = earliest(wake, nextTry(next, now))
			for _, r := range p.pieces(set.dataset, state.expected(subject), ranges) {
				if byDay[r.To] == nil {
					byDay[r.To] = map[string][]fillprogress.Range{}
				}
				byDay[r.To][subject] = append(byDay[r.To][subject], r)
			}
		}
		if err := p.store.Put(ctx, changed); err != nil {
			return wake, fmt.Errorf("store the fill progress of %s: %w", set.dataset, err)
		}
		wants = append(wants, p.wantsOf(set, byDay)...)
	}
	left, err := h.sendFill(ctx, p, wants)
	if left {
		wake = earliest(wake, now.Add(catchUpEvery))
	}
	return wake, err
}

// earliest is the earlier of two times, a zero time counting as none.
func earliest(a, b time.Time) time.Time {
	if a.IsZero() || (!b.IsZero() && b.Before(a)) {
		return b
	}
	return a
}

// nextTry is the first end of a backoff of p after now, zero when there is none.
func nextTry(p fillprogress.Progress, now time.Time) time.Time {
	var out time.Time
	for _, at := range []time.Time{p.NextTryAt, p.NewNextTryAt} {
		if at.After(now) {
			out = earliest(out, at)
		}
	}
	return out
}

// wantsOf is one want per job of the set and day, leaving out what a pending request already asks.
func (p *fillPass) wantsOf(set fillSet, byDay map[contracts.Day]map[string][]fillprogress.Range) []fillWant {
	var out []fillWant
	for day, asked := range byDay {
		maps.DeleteFunc(asked, func(subject string, ranges []fillprogress.Range) bool {
			return p.isPending(set.dataset, subject, ranges)
		})
		if len(asked) == 0 {
			continue
		}
		for _, job := range repairJobsOf(set.dataset) {
			if job.Calendar == "" || job.Calendar == set.calendar {
				out = append(out, fillWant{set: set, job: job.ID, day: day, asked: asked})
			}
		}
	}
	return out
}

// isPending reports whether pending requests already ask every one of the ranges of the subject.
func (p *fillPass) isPending(dataset, subject string, ranges []fillprogress.Range) bool {
	for _, r := range ranges {
		found := false
		for _, req := range p.pending {
			found = found || req.set.dataset == dataset && slices.Contains(req.asked[subject], r)
		}
		if !found {
			return false
		}
	}
	return true
}

// sendFill makes the fillCap newest requests, so that new days do not wait for old holes, and queues them oldest
// first: a job reaches back to the newest day stored before the asked one. left says that some wants remain.
func (h *consoleHost) sendFill(ctx context.Context, p *fillPass, wants []fillWant) (left bool, err error) {
	slices.SortFunc(wants, func(a, b fillWant) int { return cmp.Or(cmp.Compare(b.day, a.day), cmp.Compare(a.job, b.job)) })
	if len(wants) > fillCap {
		wants, left = wants[:fillCap], true
	}
	slices.Reverse(wants)
	for _, w := range wants {
		force, err := h.force(ctx, w)
		if err != nil {
			return left, err
		}
		res, err := h.post.Enqueue(ctx, jobrequest.Request{JobID: w.job, Day: string(w.day), Force: force})
		if err != nil {
			return left, fmt.Errorf("request %s of %s: %w", w.job, w.day, err)
		}
		if res.Outcome != jobrequest.EnqueueCreated && res.Outcome != jobrequest.EnqueueExisting {
			left = true
			continue
		}
		req, ok := p.pending[res.Row.ID]
		if !ok {
			req = fillRequest{set: w.set, asked: map[string][]fillprogress.Range{}}
			p.pending[res.Row.ID] = req
		}
		maps.Copy(req.asked, w.asked)
	}
	if h.log != nil && len(wants) > 0 {
		h.log.Info("fill pass", "component", "ot", "requested", len(wants), "left", left)
	}
	return left, nil
}

// force reports whether a want needs a forced run. From the start of the contracts on, the store's gaps override the
// ledger; before it a run skips a key the ledger marks present, also when its days are lost. A forced run re-runs every
// present key of the job on the day, so it is asked only when a wanted key is marked.
func (h *consoleHost) force(ctx context.Context, w fillWant) (bool, error) {
	if w.day >= w.set.from {
		return false, nil
	}
	present, err := h.ledger.Present(ctx, w.day)
	if err != nil {
		return false, fmt.Errorf("read the marks of %s: %w", w.day, err)
	}
	for subject := range w.asked {
		if present[contracts.ExpectedKey{DatasetID: w.set.dataset, SubjectKey: subject}] == store.StatusPresent {
			return true, nil
		}
	}
	return false, nil
}

// filled is the set of the datasets the pass fills; a nil pass fills none.
func (p *fillPass) filled() map[string]bool {
	out := map[string]bool{}
	if p != nil {
		for _, s := range p.sets {
			out[s.dataset] = true
		}
	}
	return out
}

// auditFill checks the days that are already done. Progress that moves back over a lost day makes a pass due.
func (h *consoleHost) auditFill(ctx context.Context, p *fillPass, dataset string) error {
	p.run.Lock()
	defer p.run.Unlock()
	now := h.clk.Now().UTC()
	for _, set := range p.sets {
		if set.dataset != dataset {
			continue
		}
		if err := p.audit(ctx, set, now); err != nil {
			return err
		}
	}
	return nil
}

func (p *fillPass) audit(ctx context.Context, set fillSet, now time.Time) error {
	rows, err := p.rows(ctx, set, set.subjects)
	if err != nil {
		return err
	}
	var first, last contracts.Day
	for _, row := range rows {
		if row.StartDay != "" && row.DoneThrough != "" {
			if first == "" || row.StartDay < first {
				first = row.StartDay
			}
			last = max(last, row.DoneThrough)
		}
	}
	if first == "" {
		return nil // nothing is done yet
	}
	valued, err := p.valued(ctx, set.dataset, first, last)
	if err != nil {
		return err
	}
	sessions, err := p.sessions(ctx, set.calendar, first, last)
	if err != nil {
		return err
	}
	var changed []fillprogress.Progress
	for _, subject := range set.subjects {
		row := rows[subject]
		if next := fillprogress.Audit(row, sessions, valued[subject], now); next.DoneThrough != row.DoneThrough {
			changed = append(changed, next)
		}
	}
	if len(changed) == 0 {
		return nil
	}
	if err := p.store.Put(ctx, changed); err != nil {
		return fmt.Errorf("store the fill progress of %s: %w", set.dataset, err)
	}
	p.wakeAt(now)
	return nil
}

// fillFinished records the answer of a request of the pass and calls Plan again.
func (h *consoleHost) fillFinished(ctx context.Context, id int64, out outcome) {
	p := h.fillPassOf()
	if p == nil {
		return
	}
	p.run.Lock()
	defer p.run.Unlock()
	req, ok := p.pending[id]
	if !ok {
		return
	}
	delete(p.pending, id)
	if out.state == jobrequest.StateInterrupted || out.state == jobrequest.StateWithdrawn {
		return
	}
	ctx, cancel := clockTimeout(ctx, h.clk, syncTimeout)
	defer cancel()
	if err := h.recordFill(ctx, p, req, out); err != nil {
		h.fillWarn("fill progress not recorded", err)
	}
}

func (h *consoleHost) recordFill(ctx context.Context, p *fillPass, req fillRequest, out outcome) error {
	now := h.clk.Now().UTC()
	due, err := p.dueDay(ctx, req.set.calendar, now)
	if err != nil || due == "" {
		return err
	}
	subjects := slices.Sorted(maps.Keys(req.asked))
	state, err := p.load(ctx, req.set, subjects, due)
	if err != nil {
		return err
	}
	var changed []fillprogress.Progress
	for _, subject := range subjects {
		row, asked, valued := state.rows[subject], req.asked[subject], state.valued[subject]
		missing := lacks(state.expected(subject), valued, asked)
		switch failure := fillFailure(out, subject); {
		case failure != "" && missing:
			row = fillprogress.Failed(row, asked, now, failure)
		case fillRan(out, subject) || !missing:
			row = fillprogress.Answered(row, asked, valued, now)
		}
		// Else the job did not run the key (lease_held, input waiting): the row stays and the days are asked again.
		next, _ := fillprogress.Plan(row, state.expected(subject), valued, now)
		if at := nextTry(next, now); !at.IsZero() {
			p.wakeAt(at)
		}
		changed = append(changed, next)
	}
	if err := p.store.Put(ctx, changed); err != nil {
		return fmt.Errorf("store the fill progress of %s: %w", req.set.dataset, err)
	}
	return nil
}

// fillFailure is why the request failed for the subject, empty when the source answered.
func fillFailure(out outcome, subject string) string {
	for _, l := range out.lines {
		if l.Subject == subject && l.ErrorCode != "" {
			return l.ErrorCode
		}
	}
	if out.state != jobrequest.StateDone {
		return out.reason
	}
	return ""
}

// fillRan reports whether the job of the request ran for the subject.
func fillRan(out outcome, subject string) bool {
	return slices.ContainsFunc(out.lines, func(l jobrequest.KeyLine) bool {
		return l.Subject == subject && (l.Group == runner.GroupRan || l.Group == runner.GroupRerun)
	})
}

// lacks reports whether an expected day of asked has no value.
func lacks(expected, valued []contracts.Day, asked []fillprogress.Range) bool {
	return slices.ContainsFunc(expected, func(d contracts.Day) bool {
		inside := slices.ContainsFunc(asked, func(r fillprogress.Range) bool { return r.From <= d && d <= r.To })
		return inside && !slices.Contains(valued, d)
	})
}

// pieces cuts each range into pieces one request of the dataset's job reaches over.
func (p *fillPass) pieces(dataset string, expected []contracts.Day, ranges []fillprogress.Range) []fillprogress.Range {
	span := fillSpan[dataset]
	var out []fillprogress.Range
	for _, r := range ranges {
		var piece fillprogress.Range
		for _, d := range expected {
			if d < r.From || d > r.To {
				continue
			}
			if piece.From != "" && d >= addDays(piece.From, span) {
				out = append(out, piece)
				piece = fillprogress.Range{}
			}
			if piece.From == "" {
				piece.From = d
			}
			piece.To = d
		}
		if piece.From != "" {
			out = append(out, piece)
		}
	}
	return out
}

func addDays(d contracts.Day, n int) contracts.Day {
	return contracts.Day(completeness.ObservationDay(d).AddDays(n))
}
