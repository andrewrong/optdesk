package reconcile

import (
	"context"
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
	return &dayMemo{done: done, waits: wake.waits, stuck: wake.stuck, feeds: wake.feeds, token: token}, nil
}

// pendingCheck checks only what is due: the jobs and days whose waits have come, the jobs that wait for those, the
// days a backfill has touched and what req names on today. The cursor moves over the days that are done.
func (r *reconciler) pendingCheck(ctx context.Context, today contracts.Day, req shared.Request) error {
	walk := shared.WalkOf(ctx)
	walk.Target()
	start := r.clk.Now()
	cur, err := r.ledger.Cursor(ctx)
	if err != nil {
		return err
	}
	days, sessionsByDay, err := r.walk(ctx, cur.Day, today)
	if err != nil {
		return err
	}
	maps.DeleteFunc(r.memory.days, func(d contracts.Day, _ *dayMemo) bool { return !slices.Contains(days, d) })
	looked := map[string]bool{} // the jobs checked on this day and the days before it
	prefix := true
	for _, d := range days {
		m := r.memory.days[d]
		ids, whole := r.dueOn(m, d, today, req, start, looked)
		switch {
		case whole:
			walk.Check(d)
			for _, j := range r.jobs {
				looked[j.ID()] = true
				walk.Plan(j.ID())
			}
			m, err = r.checkWhole(ctx, d, today, sessionsByDay[d], start)
		case len(ids) > 0:
			walk.Check(d)
			walk.Plan(ids...)
			m, err = r.checkJobs(ctx, d, today, sessionsByDay[d], ids, m, start)
		}
		if err != nil {
			return err
		}
		r.memory.days[d] = m
		prefix = prefix && m.done
		if !prefix {
			continue
		}
		if err := r.ledger.SetCursor(ctx, store.Cursor{Day: d}); err != nil {
			return err
		}
	}
	r.publishWake(ctx)
	return nil
}

// dueOn says what of day is to be checked: all of it (whole), or the jobs ids, which are also added to looked.
func (r *reconciler) dueOn(
	m *dayMemo, day, today contracts.Day, req shared.Request, now time.Time, looked map[string]bool,
) (ids []string, whole bool) {
	if m == nil || m.token != r.settled.token(day) || (req.Today && day == today) {
		return nil, true
	}
	due := map[string]bool{}
	for _, w := range m.waits {
		if w.at.IsZero() || w.at.After(now) {
			continue
		}
		if w.whole {
			return nil, true
		}
		due[w.job] = true
	}
	if day == today {
		for _, id := range req.Jobs {
			due[id] = r.jobByID(id) != nil
		}
	}
	maps.DeleteFunc(due, func(_ string, is bool) bool { return !is })
	maps.Copy(looked, due)
	// A key that waits for a job which is checked now, or was on an earlier day, is checked after it.
	for n := -1; n != len(due); {
		n = len(due)
		for _, w := range m.waits {
			if w.at.IsZero() && slices.ContainsFunc(w.on, func(id string) bool { return looked[id] }) {
				due[w.job], looked[w.job] = true, true
			}
		}
	}
	return slices.Sorted(maps.Keys(due)), false
}

// checkJobs runs the due keys of the jobs ids on day, as a full check does, and returns prev with what the jobs
// planned for it leave open. It plans those jobs, their dependents and the upstreams and input jobs of these, and writes no
// expected keys and no window, which a plan of a part of the jobs would cut.
func (r *reconciler) checkJobs(
	ctx context.Context, day, today contracts.Day, sess daySessions, ids []string, prev *dayMemo, start time.Time,
) (*dayMemo, error) {
	part := *r
	part.jobs = r.jobsAround(ids, prev.feeds)
	p, err := part.plan(ctx, day, sess)
	if err != nil {
		return nil, err
	}
	closes, err := r.storedCloses(ctx, day, p)
	if err != nil {
		return nil, err
	}
	present, err := r.presentOn(ctx, day)
	if err != nil {
		return nil, err
	}
	due, _ := dueJobsOf(p, present)
	due.order = slices.DeleteFunc(due.order, func(j contracts.Job) bool { return !slices.Contains(ids, j.ID()) })
	if _, err := r.runJobs(ctx, newDayCtx(day, p, sess, false), due, closes); err != nil {
		return nil, err
	}
	wake := wakeCalc{start: start}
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
	m := mergeMemo(prev, part.jobs, ids, wake)
	if len(m.waits) == 0 && day < today && !wake.planFailed {
		r.settled.put(day, m.done, m.token)
	}
	return m, nil
}

// mergeMemo is prev with what was waited for by the planned jobs replaced by what wake holds; ids are those of them
// that were due.
func mergeMemo(prev *dayMemo, jobs []contracts.Job, ids []string, wake wakeCalc) *dayMemo {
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
		if !slices.Contains(ids, w.job) {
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
