package reconcile

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store"
)

// The keys of a runner.Ledgered job are decided by the work ledger alone. Everything the runner would read about such
// a key (its mark, the gap of the store, its run history, the marks of its inputs) is left unread here: the verdict of
// the ledger stands in for the mark.

func ledgeredOf(job contracts.Job) (runner.Ledgered, bool) {
	l, ok := job.(runner.Ledgered)
	return l, ok
}

// ledgerCheck gives the ledger jobs of the reconciler the context of one check.
func (r *reconciler) ledgerCheck(ctx context.Context) context.Context {
	for _, j := range r.jobs {
		if l, ok := ledgeredOf(j); ok {
			return l.LedgerCheck(ctx) // one ledger answers for all of them
		}
	}
	return ctx
}

func verdictOf(ctx context.Context, job contracts.Job, day contracts.Day, k contracts.ExpectedKey) (runner.LedgerVerdict, error) {
	l, _ := ledgeredOf(job)
	v, err := l.LedgerVerdict(ctx, day, k)
	if err != nil {
		return v, fmt.Errorf("work ledger of %s %s on %s: %w", k.DatasetID, k.SubjectKey, day, err)
	}
	return v, nil
}

// presentFor are the marks of the day as the keys of p are judged: a ledger key counts as present unless its ledger
// lets it run now (a held one is left out, it is not yet due), every other key as presentOn says. The marks are not
// read when p has no other key.
func (r *reconciler) presentFor(
	ctx context.Context, day contracts.Day, p plan, keys []contracts.ExpectedKey,
) (map[contracts.ExpectedKey]store.PresentStatus, error) {
	present := map[contracts.ExpectedKey]store.PresentStatus{}
	if slices.ContainsFunc(keys, func(k contracts.ExpectedKey) bool { _, ok := ledgeredOf(p.job[k]); return !ok }) {
		var err error
		if present, err = r.presentOn(ctx, day); err != nil {
			return nil, err
		}
	}
	for _, k := range keys {
		if _, ok := ledgeredOf(p.job[k]); !ok {
			continue
		}
		delete(present, k)
		if p.held[k] {
			continue
		}
		v, err := verdictOf(ctx, p.job[k], day, k)
		if err != nil {
			return nil, err
		}
		if v.State != runner.LedgerRun {
			present[k] = store.StatusPresent
		}
	}
	return present, nil
}

// marksIfAny are the marks of the day, not read when every key of p is a ledger key.
func (r *reconciler) marksIfAny(ctx context.Context, day contracts.Day, p plan) (map[contracts.ExpectedKey]store.PresentStatus, error) {
	if slices.ContainsFunc(p.keys, func(k contracts.ExpectedKey) bool { _, ok := ledgeredOf(p.job[k]); return !ok }) {
		return r.presentOn(ctx, day)
	}
	return map[contracts.ExpectedKey]store.PresentStatus{}, nil
}

// waitedFor reports whether noteWake looks at k: it is missing, and not a ledger key whose slot has come, for which
// noteLedger says when it is tried again and a waiting one has no time.
func waitedFor(p plan, present map[contracts.ExpectedKey]store.PresentStatus, k contracts.ExpectedKey) bool {
	if _, ok := present[k]; ok {
		return false
	}
	_, ledger := ledgeredOf(p.job[k])
	return !ledger || p.held[k]
}

// noteLedger adds to w the times the ledger tries keys of p again and reports whether there is one.
func (r *reconciler) noteLedger(ctx context.Context, w *wakeCalc, day contracts.Day, p plan) (bool, error) {
	later := false
	for _, k := range p.keys {
		job := p.job[k]
		if _, ok := ledgeredOf(job); !ok || p.held[k] {
			continue
		}
		v, err := verdictOf(ctx, job, day, k)
		if err != nil {
			return false, err
		}
		if v.State == runner.LedgerLater {
			w.add(waitEntry{job: job.ID(), key: k, at: v.At, reason: wakeForRetry})
			later = true
		}
	}
	return later, nil
}

// ledgerKeys runs, one after the other, the keys of a ledger job that its ledger lets run. No mark is read, no
// key is closed and no attempt is counted here; the order of the upstreams is kept only among the runs of this call.
func (r *reconciler) ledgerKeys(
	ctx context.Context, dc *dayCtx, job contracts.Job, keys []contracts.ExpectedKey, closes map[string]time.Time,
) (jobTurn, jobEnd) {
	t := jobTurn{complete: true}
	var end jobEnd
	if slices.ContainsFunc(runner.RulesOf(job).After, dc.running) {
		return jobTurn{skipped: true}, end
	}
	runs, err := r.ledger.Runs(ctx, dc.day)
	if err != nil {
		return jobTurn{err: err}, end
	}
	for _, k := range keys {
		v, err := verdictOf(ctx, job, dc.day, k)
		if err != nil {
			return jobTurn{err: err}, end
		}
		if v.State != runner.LedgerRun {
			continue
		}
		attempt := 1
		for _, run := range runs {
			if run.Key == k {
				attempt++
			}
		}
		now := r.clk.Now()
		closeAt := closes[k.DatasetID]
		rec, err := r.kr.RunKey(ctx, job, dc.day, k, attempt, closeAt, deadlineFor(job, closeAt, now), r.plainReason(dc, closeAt, now))
		if err != nil {
			return jobTurn{err: err}, end
		}
		end.add(rec)
	}
	return t, end
}

// backfillState is backfillMarks with the runs of the day by key.
func (r *reconciler) backfillState(
	ctx context.Context, day contracts.Day, p plan, keys []contracts.ExpectedKey, opt runner.BackfillOptions,
) (map[contracts.ExpectedKey]store.PresentStatus, map[contracts.ExpectedKey][]store.Run, error) {
	// A call that names no key and forces none runs of the ledger jobs only what their ledger lets run.
	present, err := r.backfillMarks(ctx, day, p, keys, opt)
	if err != nil {
		return nil, nil, err
	}
	runs, err := r.ledger.Runs(ctx, day)
	if err != nil {
		return nil, nil, err
	}
	return present, runsByKey(runs), nil
}

// upstreamMark is consoleMark for a job that keeps the order of its upstreams by the run ledger: a ledger job's
// inputs are judged by its ledger alone.
func (r *reconciler) upstreamMark(ctx context.Context, dc *dayCtx, job contracts.Job) (string, error) {
	if _, ledger := ledgeredOf(job); ledger {
		return "", nil
	}
	return r.consoleMark(ctx, dc, job)
}

// backfillMarks are the marks BackfillWith judges its keys by. A ledger key that is named or forced is run whatever
// the ledger holds: the job's own gate judges it.
func (r *reconciler) backfillMarks(
	ctx context.Context, day contracts.Day, p plan, keys []contracts.ExpectedKey, opt runner.BackfillOptions,
) (map[contracts.ExpectedKey]store.PresentStatus, error) {
	if !opt.Force && len(opt.Subjects) == 0 {
		due := p
		due.held = nil
		return r.presentFor(ctx, day, due, keys)
	}
	others := slices.DeleteFunc(slices.Clone(keys), func(k contracts.ExpectedKey) bool {
		_, ledger := ledgeredOf(p.job[k])
		return ledger
	})
	return r.presentFor(ctx, day, p, others)
}

// onlyLedgerJobs reports that every job of the reconciler is decided by its ledger.
func (r *reconciler) onlyLedgerJobs() bool {
	return !slices.ContainsFunc(r.jobs, func(j contracts.Job) bool {
		_, ledger := ledgeredOf(j)
		return !ledger
	})
}

// statusOfRun is what the line of a ledger key says of its run.
func statusOfRun(rec store.Run) store.PresentStatus {
	switch {
	case rec.Status != store.RunDone || rec.ErrorCode != "":
		return ""
	case rec.UsableN > 0:
		return store.StatusPresent
	}
	return store.StatusNoValue
}

// ledgerUpstream is the state of an upstream that is a ledger job: ok when its ledger has ended every key.
func ledgerUpstream(ctx context.Context, job contracts.Job, day contracts.Day, keys []contracts.ExpectedKey) (upState, error) {
	for _, k := range keys {
		v, err := verdictOf(ctx, job, day, k)
		if err != nil {
			return upMissing, err
		}
		if v.State != runner.LedgerSettled {
			return upEnded, nil
		}
	}
	return upOK, nil
}
