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
	"github.com/andrewrong/optdesk/internal/jobs/ivhistory"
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
// barsrefresh/job.toml and of ivhistory/job.toml, and fill_lookback_days of fxrefresh/job.toml. A longer range is cut into pieces of this size.
// A dataset without an entry is not cut: fred_series fetches from its oldest gap, however old.
var fillSpan = map[string]int{barsDataset: 400, fxDataset: 14, readingsDataset: 400}

// fillSet is the subjects of one dataset on one session calendar.
type fillSet struct {
	dataset  string
	calendar string
	subjects []string
	from     contracts.Day // the start of the contracts; see force
	// job is the only job that is asked, and the set is left alone while it is not built; empty: every job of the
	// dataset on the calendar.
	job string
	// contracts give the expected days of each subject; nil: every session of the calendar.
	contracts []completeness.Contract
	// published counts a day of a contract only once its maximum publish lag has passed.
	published bool
	// view is the name the stored days are read under; empty: dataset.
	view string
	// noValue is the name the days stored without a value are read under: the source answered them, so they are no
	// gap; empty: the dataset has none.
	noValue string
	// planned takes the subjects from the keys job plans now, not from a list fixed at the start.
	planned bool
	// checkMarks forces a run over a marked key on any day: the store's gaps never override the ledger for these keys.
	checkMarks bool
	// paced asks for new values at the pace of the stored observations (fill_pace.go).
	paced bool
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
	pending map[int64]fillRequest     // by request id; guarded by run
	newest  map[paceKey]contracts.Day // the newest observation of the paced subjects; guarded by run
	asks    map[paceKey]askCount      // the asks for new values of the day; guarded by run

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
	return &fillPass{store: store, obs: obs, cal: cal, sets: sets, pending: map[int64]fillRequest{},
		newest: map[paceKey]contracts.Day{}, asks: map[paceKey]askCount{}}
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
	for _, declared := range p.sets {
		set, built, err := h.resolve(ctx, p, declared, utcDay(now))
		if err != nil {
			return wake, err
		}
		closed, err := p.nextClose(ctx, set.calendar, now)
		if err != nil {
			return wake, err
		}
		wake = earliest(wake, closed)
		due, err := p.dueDay(ctx, set.calendar, now)
		if err != nil {
			return wake, err
		}
		if due == "" || !built || len(set.subjects) == 0 {
			continue
		}
		state, err := p.load(ctx, set, set.subjects, due, utcDay(now))
		if err != nil {
			return wake, err
		}
		if err := h.addConfirmed(ctx, set, state.expectedAll(set.subjects), state.valued); err != nil {
			return wake, err
		}
		observed, err := p.history(ctx, set, due)
		if err != nil {
			return wake, err
		}
		var changed []fillprogress.Progress
		byDay := map[contracts.Day]map[string][]fillprogress.Range{}
		for _, subject := range set.subjects {
			next, ranges := fillprogress.Plan(state.rows[subject], state.expected(subject), state.valued[subject], now)
			changed = append(changed, next)
			wake = earliest(wake, nextTry(next, now))
			reachable := state.expected(subject)
			if set.paced {
				reachable = p.askable(set, subject, observed[subject], reachable, utcDay(now))
			}
			for _, r := range p.pieces(set.dataset, reachable, ranges) {
				day, err := p.requestDay(ctx, set, r.To)
				if err != nil {
					return wake, err
				}
				if byDay[day] == nil {
					byDay[day] = map[string][]fillprogress.Range{}
				}
				byDay[day][subject] = append(byDay[day][subject], r)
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
		for _, job := range jobsOfSet(set) {
			out = append(out, fillWant{set: set, job: job, day: day, asked: asked})
		}
	}
	return out
}

// jobsOfSet are the ids of the jobs a want of the set asks.
func jobsOfSet(set fillSet) []string {
	if set.job != "" {
		return []string{set.job}
	}
	var out []string
	for _, job := range repairJobsOf(set.dataset) {
		if job.Calendar == "" || job.Calendar == set.calendar {
			out = append(out, job.ID)
		}
	}
	return out
}

// resolve gives set the subjects it has now. built is false when the set names a job the host does not have: nothing is
// asked for it then.
func (h *consoleHost) resolve(ctx context.Context, p *fillPass, set fillSet, today contracts.Day) (out fillSet, built bool, err error) {
	if set.job == "" {
		return set, true, nil
	}
	jobs, _, _ := h.current()
	i := slices.IndexFunc(jobs, func(j contracts.Job) bool { return j.ID() == set.job })
	if i < 0 || !set.planned {
		return set, i >= 0, nil
	}
	keys, _, err := jobs[i].Plan(ctx, today)
	if err != nil {
		return set, false, fmt.Errorf("plan %s: %w", set.job, err)
	}
	c, err := ivhistory.Contract(keys, sessionCalendar{cal: p.cal, id: set.calendar, dataset: set.dataset, log: h.log}.contract(ctx))
	if err != nil {
		return set, false, err
	}
	set.subjects = nil
	for _, s := range c.Expected.Subjects {
		set.subjects = append(set.subjects, s.ID)
	}
	return set, true, nil
}

// viewName is the name the stored days of the set are read under.
func (s fillSet) viewName() string { return cmp.Or(s.view, s.dataset) }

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
	today, counted := utcDay(h.clk.Now()), map[paceKey]bool{}
	for _, w := range wants {
		force, err := h.force(ctx, w)
		if err != nil {
			return left, err
		}
		res, err := h.post.Enqueue(ctx, jobrequest.Request{JobID: w.job, Day: string(w.day), Force: force,
			Subjects: slices.Sorted(maps.Keys(w.asked))})
		if err != nil {
			return left, fmt.Errorf("request %s of %s: %w", w.job, w.day, err)
		}
		if res.Outcome != jobrequest.EnqueueCreated && res.Outcome != jobrequest.EnqueueExisting {
			left = true
			continue
		}
		if res.Outcome == jobrequest.EnqueueCreated {
			p.countAsk(w.set.dataset, w.asked, today, counted)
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
// ledger, but only on the days a contract expects and only for the keys the runner has a contract for, so a set with
// checkMarks always looks at the marks. Before the start a run skips a key the ledger marks present, also when its days are lost. A forced run re-runs the
// present keys the request names and no other, and it is asked only when a wanted key is marked.
func (h *consoleHost) force(ctx context.Context, w fillWant) (bool, error) {
	if !w.set.checkMarks && w.day >= w.set.from {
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
			if s.job != "" {
				continue
			}
			out[s.dataset] = true
		}
	}
	return out
}

// fillsJob reports whether the pass does all the filling of the job, so the catch-up pass leaves it out.
func (p *fillPass) fillsJob(id string) bool {
	return p != nil && slices.ContainsFunc(p.sets, func(s fillSet) bool { return s.job == id })
}

// audited are the datasets the pass keeps progress of, each once: the weekly scan audits them.
func (p *fillPass) audited() []string {
	var out []string
	if p != nil {
		for _, s := range p.sets {
			if !slices.Contains(out, s.dataset) {
				out = append(out, s.dataset)
			}
		}
	}
	return out
}

// auditFill checks the days that are already done. Progress that moves back over a lost day makes a pass due.
func (h *consoleHost) auditFill(ctx context.Context, p *fillPass, dataset string) error {
	p.run.Lock()
	defer p.run.Unlock()
	now := h.clk.Now().UTC()
	for _, declared := range p.sets {
		if declared.dataset != dataset {
			continue
		}
		set, built, err := h.resolve(ctx, p, declared, utcDay(now))
		if err != nil {
			return err
		}
		if !built {
			continue
		}
		if err := h.audit(ctx, p, set, now); err != nil {
			return err
		}
	}
	return nil
}

func (h *consoleHost) audit(ctx context.Context, p *fillPass, set fillSet, now time.Time) error {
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
	valued, err := p.valued(ctx, set, first, last)
	if err != nil {
		return err
	}
	days, err := p.expectedDays(ctx, set, set.subjects, first, last, utcDay(now))
	if err != nil {
		return err
	}
	if err := h.addConfirmed(ctx, set, days, valued); err != nil {
		return err
	}
	var changed []fillprogress.Progress
	for _, subject := range set.subjects {
		row := rows[subject]
		if next := fillprogress.Audit(row, days[subject], valued[subject], now); next.DoneThrough != row.DoneThrough {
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
	state, err := p.load(ctx, req.set, subjects, due, utcDay(now))
	if err != nil {
		return err
	}
	if err := h.addConfirmed(ctx, req.set, state.expectedAll(subjects), state.valued); err != nil {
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
		if fillprogress.LongEmpty(next, valued) && !fillprogress.LongEmpty(state.rows[subject], valued) && h.log != nil {
			h.log.Warn("no data, asking weekly", "component", "ot", "dataset", req.set.dataset, "subject", subject, "from", next.GapFrom)
		}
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
	span, cut := fillSpan[dataset]
	var out []fillprogress.Range
	for _, r := range ranges {
		var piece fillprogress.Range
		for _, d := range expected {
			if d < r.From || d > r.To {
				continue
			}
			if cut && piece.From != "" && d >= addDays(piece.From, span) {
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
