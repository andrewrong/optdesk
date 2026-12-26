package reconcile

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/shared"
	"github.com/andrewrong/optdesk/internal/store"
)

// waitEntry is one thing a day waits for: a key of job, or with whole the day itself.
type waitEntry struct {
	job    string
	whole  bool
	key    contracts.ExpectedKey
	at     time.Time // zero for a key that waits for the jobs of on
	reason string
	on     []string
	// keys are the input keys a wait with a zero at is woken by; without any, it is woken by the jobs of on.
	keys []contracts.ExpectedKey
}

// dayMemo is what the last check of a day left open.
type dayMemo struct {
	done  bool
	waits []waitEntry
	// stuck are the jobs with a missing key that nothing is waited for.
	stuck map[string]bool
	// feeds are the input jobs of each job by the last plan of the whole day: a plan of a part of the jobs
	// cannot tell which job has an input key.
	feeds map[string]map[string]bool
	// plans are what the jobs planned at the last check, for a targeted check that does not ask them again.
	plans map[string]planned
	// token is the settled token of the day when it was checked: a backfill of the day changes it.
	token int
}

// memory is what the checks of this reconciler left open, per day after the cursor. ready is set by the first full
// check that succeeds. Only Reconcile uses it, under the run lease.
type memory struct {
	days  map[contracts.Day]*dayMemo
	ready bool
}

// earliest is the first thing waited for, over all days; ok false when nothing has a time.
func (m *memory) earliest() (on shared.Waiting, at time.Time, ok bool) {
	for _, day := range slices.Sorted(maps.Keys(m.days)) {
		for _, w := range m.days[day].waits {
			if w.at.IsZero() || (ok && !w.at.Before(at)) {
				continue
			}
			on = shared.Waiting{Job: w.job, Day: day, Dataset: w.key.DatasetID, Key: w.key.SubjectKey, Reason: w.reason}
			at, ok = w.at, true
		}
	}
	return on, at, ok
}

// publishWake sets what NextWake answers from the memory and reports what is waited for.
func (r *reconciler) publishWake(ctx context.Context) {
	watched := map[dayKey]bool{}
	for day, m := range r.memory.days {
		for _, w := range m.waits {
			for _, k := range w.keys {
				watched[dayKey{day, k}] = true
			}
		}
	}
	r.board.watch(watched)
	on, at, ok := r.memory.earliest()
	calc := wakeCalc{}
	if ok {
		calc.at, calc.reason = at, on.Reason
		shared.WalkOf(ctx).Wait(on)
	}
	r.wake.set(calc, true)
}

// checkWhole checks all jobs of day and returns what it leaves open. A past day that waits for nothing, with every
// Plan answered, becomes settled.
func (r *reconciler) checkWhole(
	ctx context.Context, day, today contracts.Day, sess daySessions, start time.Time,
) (*dayMemo, error) {
	_, _, token := r.settled.get(day)
	wake := wakeCalc{start: start}
	done, err := r.reconcileOn(ctx, day, sess, &wake)
	if err != nil {
		return nil, err
	}
	if len(wake.waits) == 0 && day < today && !wake.planFailed {
		r.settled.put(day, done, token)
	}
	return &dayMemo{done: done, waits: wake.waits, stuck: wake.stuck, feeds: wake.feeds, token: token,
		plans: cacheOf(ctx).answered(day, nil)}, nil
}

// maxArrivalRounds bounds how often one call follows inputs that arrive while it runs.
const maxArrivalRounds = 8

// pendingCheck checks only what is due: the jobs and days whose waits have come, the keys whose inputs arrived, the
// days a backfill has touched and what req names on today. The cursor moves over the days that are done.
func (r *reconciler) pendingCheck(ctx context.Context, today contracts.Day, req shared.Request) error {
	shared.WalkOf(ctx).Target()
	start := r.clk.Now()
	cur, err := r.ledger.Cursor(ctx)
	if err != nil {
		return err
	}
	grown := r.board.takeGrown(req.Woken)
	days, sessionsByDay, err := r.walkOpen(ctx, cur.Day, today, grown)
	if err != nil {
		r.board.giveBack(nil, grown)
		return err
	}
	maps.DeleteFunc(r.memory.days, func(d contracts.Day, _ *dayMemo) bool { return !slices.Contains(days, d) })
	arrived := r.board.take()
	if err := r.checkRound(ctx, today, req, days, sessionsByDay, arrived, grown, start); err != nil {
		r.board.giveBack(arrived, grown)
		return err
	}
	return r.followArrivals(ctx, today, days, sessionsByDay, start)
}

// walkOpen are the days a targeted check may look at: those after the cursor, and those up to it that runs have
// stored data of or that still wait, which a key planned after the cursor passed leaves.
func (r *reconciler) walkOpen(
	ctx context.Context, cursor, today contracts.Day, grown map[contracts.Day]bool,
) ([]contracts.Day, map[contracts.Day]daySessions, error) {
	open := maps.Clone(grown)
	if open == nil {
		open = map[contracts.Day]bool{}
	}
	for day, m := range r.memory.days {
		if len(m.waits) > 0 {
			open[day] = true
		}
	}
	from := cursor
	for day := range open {
		if day <= from {
			before, err := time.Parse(time.DateOnly, string(day))
			if err != nil {
				return nil, nil, fmt.Errorf("day %s: %w", day, err)
			}
			from = contracts.Day(before.AddDate(0, 0, -1).Format(time.DateOnly))
		}
	}
	days, sessions, err := r.walk(ctx, from, today)
	if err != nil {
		return nil, nil, err
	}
	return slices.DeleteFunc(days, func(d contracts.Day) bool { return d <= cursor && !open[d] }), sessions, nil
}

// followArrivals publishes what is waited for and, while an input that a key waits for was marked by this call,
// checks the keys it wakes in the same call.
func (r *reconciler) followArrivals(
	ctx context.Context, today contracts.Day, days []contracts.Day, sessions map[contracts.Day]daySessions, start time.Time,
) error {
	r.publishWake(ctx)
	for n := 0; n < maxArrivalRounds && r.board.relevant(); n++ {
		arrived := r.board.take()
		if err := r.checkRound(ctx, today, shared.Request{}, days, sessions, arrived, nil, start); err != nil {
			r.board.giveBack(arrived, nil)
			return err
		}
		r.publishWake(ctx)
	}
	return nil
}

// checkRound checks once what is due of days and moves the cursor over those that are done.
func (r *reconciler) checkRound(
	ctx context.Context, today contracts.Day, req shared.Request, days []contracts.Day,
	sessions map[contracts.Day]daySessions, arrived map[dayKey]bool, grown map[contracts.Day]bool, start time.Time,
) error {
	cur, err := r.ledger.Cursor(ctx)
	if err != nil {
		return err
	}
	walk := shared.WalkOf(ctx)
	looked := map[string]bool{} // the jobs checked on this day and the days before it
	prefix := true
	for _, d := range days {
		m := r.memory.days[d]
		due, whole := r.dueOn(m, d, today, req, start, looked, arrived)
		again := !whole && grown[d]
		if again {
			if err := r.addNewKeys(ctx, d, sessions[d], m, due); err != nil {
				return err
			}
		}
		var err error
		switch {
		case whole:
			walk.Check(d)
			for _, j := range r.jobs {
				looked[j.ID()] = true
				walk.Plan(j.ID())
			}
			m, err = r.checkWhole(ctx, d, today, sessions[d], start)
		case len(due) > 0:
			walk.Check(d)
			walk.Plan(slices.Collect(maps.Keys(due))...)
			m, err = r.checkJobs(ctx, d, today, sessions[d], due, m, start)
		case again:
			walk.Check(d)
			m.plans = cacheOf(ctx).answered(d, m.plans)
		}
		if err != nil {
			return err
		}
		r.memory.days[d] = m
		if d <= cur.Day {
			continue // the cursor never goes back
		}
		prefix = prefix && m.done
		if !prefix {
			continue
		}
		if err := r.ledger.SetCursor(ctx, store.Cursor{Day: d}); err != nil {
			return err
		}
	}
	return nil
}

// addNewKeys plans the whole of day again, after runs stored data of it, and adds to due the keys that the stored
// plan of the day lacks, which it stores with their windows.
func (r *reconciler) addNewKeys(
	ctx context.Context, day contracts.Day, sess daySessions, m *dayMemo, due selection,
) error {
	p, err := r.plan(ctx, day, sess)
	if err != nil {
		return err
	}
	walk := shared.WalkOf(ctx)
	for _, j := range r.jobs {
		walk.Plan(j.ID())
	}
	m.feeds = feedsOf(p)
	if len(p.failed) > 0 {
		r.settled.forget(day) // its keys are not all known: the next check of the day is a whole one
	}
	stored, _, err := r.ledger.Expected(ctx, day)
	if err != nil {
		return err
	}
	added := false
	for _, k := range p.keys {
		if !slices.Contains(stored, k) {
			due.add(p.job[k].ID(), k)
			added = true
		}
	}
	if !added {
		return nil
	}
	if err := r.ledger.PutExpected(ctx, day, p.hash, p.keys); err != nil {
		return err
	}
	_, err = r.putWindows(ctx, p, sess)
	return err
}

// dueOn says what of day is to be checked: all of it (whole), or the keys of due, whose jobs are added to looked.
func (r *reconciler) dueOn(
	m *dayMemo, day, today contracts.Day, req shared.Request, now time.Time, looked map[string]bool, arrived map[dayKey]bool,
) (due selection, whole bool) {
	if m == nil || m.token != r.settled.token(day) || (req.Today && day == today) {
		return nil, true
	}
	due = selection{}
	for _, w := range m.waits {
		switch {
		case w.at.IsZero():
			if slices.ContainsFunc(w.keys, func(k contracts.ExpectedKey) bool { return arrived[dayKey{day, k}] }) {
				due.add(w.job, w.key)
			}
		case !w.at.After(now):
			if w.whole {
				return nil, true
			}
			due.add(w.job, w.key)
		}
	}
	if day == today {
		for _, id := range req.Jobs {
			if r.jobByID(id) != nil {
				due[id] = nil
			}
		}
	}
	for id := range due {
		looked[id] = true
	}
	// A key with no input to watch that waits for a job which is checked now, or was on an earlier day, is checked
	// after it.
	for n := -1; n != len(looked); {
		n = len(looked)
		for _, w := range m.waits {
			if w.at.IsZero() && len(w.keys) == 0 && slices.ContainsFunc(w.on, func(id string) bool { return looked[id] }) {
				due.add(w.job, w.key)
				looked[w.job] = true
			}
		}
	}
	return due, false
}

// checkJobs runs the keys of due on day, as a full check does, and returns prev with what the jobs
// planned for it leave open. It plans those jobs, their dependents and the upstreams and input jobs of these, and writes no
// expected keys and no window, which a plan of a part of the jobs would cut.
func (r *reconciler) checkJobs(
	ctx context.Context, day, today contracts.Day, sess daySessions, sel selection, prev *dayMemo, start time.Time,
) (*dayMemo, error) {
	ids := slices.Sorted(maps.Keys(sel))
	part := *r
	part.jobs = r.jobsAround(ids, prev.feeds)
	// Only the due jobs and what depends on them are asked again; the others answer as at the last check.
	ask := r.andDependents(ids, prev.feeds)
	cacheOf(ctx).seed(day, prev.plans, ask)
	p, err := part.plan(ctx, day, sess)
	if err != nil {
		return nil, err
	}
	closes, err := r.storedCloses(ctx, day, p)
	if err != nil {
		return nil, err
	}
	present, err := r.presentFor(ctx, day, p, p.keys)
	if err != nil {
		return nil, err
	}
	due, _ := dueJobsOf(p, present)
	due.order = slices.DeleteFunc(due.order, func(j contracts.Job) bool {
		keys := slices.DeleteFunc(due.keys[j.ID()], func(k contracts.ExpectedKey) bool { return !sel.has(j.ID(), k) })
		due.keys[j.ID()] = keys
		return len(keys) == 0
	})
	if _, err := r.runJobs(ctx, newDayCtx(day, p, sess, false), due, closes); err != nil {
		return nil, err
	}
	wake := wakeCalc{start: start}
	if slices.ContainsFunc(p.keys, func(k contracts.ExpectedKey) bool {
		_, ledger := ledgeredOf(p.job[k])
		return !ledger
	}) {
		if err := r.askAfterData(ctx, day, len(present)); err != nil {
			return nil, err
		}
	}
	if _, err := r.noteLedger(ctx, &wake, day, p); err != nil {
		return nil, err
	}
	more, failed, err := part.unstoredKeys(ctx, day, sess)
	if err != nil {
		return nil, err
	}
	wake.planFailed = failed || len(p.failed) > 0
	if more.job != "" || r.planFailedOpen(p, sess) {
		if more.job == "" {
			more.job = p.failed[0].ID()
		}
		wake.add(waitEntry{job: more.job, key: more.key, whole: true, at: r.clk.Now().Add(wakeRetry), reason: wakeForRetry})
	}
	if err := r.noteWake(ctx, &wake, day, p, sess, closes); err != nil {
		return nil, err
	}
	m := mergeMemo(prev, part.jobs, sel, wake)
	m.plans = cacheOf(ctx).answered(day, prev.plans)
	if len(m.waits) == 0 && day < today && !wake.planFailed {
		r.settled.put(day, m.done, m.token)
	}
	return m, nil
}

// mergeMemo is prev with what was waited for by the planned jobs replaced by what wake holds; sel are the keys that
// were due.
func mergeMemo(prev *dayMemo, jobs []contracts.Job, sel selection, wake wakeCalc) *dayMemo {
	planned := map[string]bool{}
	for _, j := range jobs {
		planned[j.ID()] = true
	}
	m := &dayMemo{token: prev.token, feeds: prev.feeds, stuck: maps.Clone(wake.stuck)}
	if m.stuck == nil {
		m.stuck = map[string]bool{}
	}
	for id := range prev.stuck {
		if !planned[id] {
			m.stuck[id] = true
		}
	}
	for _, w := range prev.waits {
		if !planned[w.job] {
			m.waits = append(m.waits, w)
		}
	}
	for _, w := range wake.waits {
		if !sel.has(w.job, w.key) {
			w.at = keptTime(prev.waits, w)
		}
		m.waits = append(m.waits, w)
	}
	m.done = len(m.waits) == 0 && len(m.stuck) == 0
	return m
}

// keptTime is the time of w, a wait of a job that was planned but not due: the one it had before when that is
// earlier, so that a retry "15 minutes from now" is not put off by every check of another job.
func keptTime(before []waitEntry, w waitEntry) time.Time {
	for _, old := range before {
		if old.job == w.job && old.key == w.key && old.reason == w.reason && !old.at.IsZero() && old.at.Before(w.at) {
			return old.at
		}
	}
	return w.at
}

// storedCloses are the closes of the stored windows of the datasets of the plan.
func (r *reconciler) storedCloses(ctx context.Context, day contracts.Day, p plan) (map[string]time.Time, error) {
	closes := map[string]time.Time{}
	for _, k := range p.keys {
		if _, ok := closes[k.DatasetID]; ok {
			continue
		}
		at, err := r.closeOf(ctx, k.DatasetID, day)
		if err != nil {
			return nil, err
		}
		closes[k.DatasetID] = at
	}
	return closes, nil
}

// unstoredKeys plans the day again after the runs and finds a key that the stored plan of the day lacks: only
// a check of the whole day stores it. failed reports that a Plan failed here.
func (r *reconciler) unstoredKeys(
	ctx context.Context, day contracts.Day, sess daySessions,
) (more newKey, failed bool, err error) {
	after, err := r.planLogged(ctx, day, sess, slog.New(slog.DiscardHandler))
	if err != nil {
		return newKey{}, false, err
	}
	stored, _, err := r.ledger.Expected(ctx, day)
	if err != nil {
		return newKey{}, false, err
	}
	for _, k := range after.keys {
		if !slices.Contains(stored, k) {
			return newKey{job: after.job[k].ID(), key: k}, len(after.failed) > 0, nil
		}
	}
	return newKey{}, len(after.failed) > 0, nil
}

// waitsOn are the jobs a key of job is left to: its upstreams and the jobs of its inputs.
func waitsOn(p plan, job contracts.Job, k contracts.ExpectedKey) []string {
	on := slices.Clone(runner.RulesOf(job).After)
	if d, ok := job.(inputDeclarer); ok {
		for _, in := range d.Inputs(k) {
			if j := p.job[in]; j != nil {
				on = append(on, j.ID())
			}
		}
	}
	return on
}
