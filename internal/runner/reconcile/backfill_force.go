package reconcile

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/shared"
	"github.com/andrewrong/optdesk/internal/store"
)

var _ runner.ForceBackfiller = (*reconciler)(nil)

const (
	// reasonSlotNear is the reason of a key not reached because a slot start lies inside the next key's bound.
	reasonSlotNear = "slot_near"
	// reasonStopped is the reason of a key not reached because the call was cancelled or failed.
	reasonStopped = "stopped"
	// reasonBareCut is the reason of a bare run cut at the job's run bound.
	reasonBareCut = "cut_at_bound"
	// reasonNoValue is the reason of a bare run whose job answered a NoValue error.
	reasonNoValue = "no_value"
	// holdMargin is added to a key's run bound when the hold is asked: the Finish timeout (30 s) and the
	// SyncKeys timeout (2 min) that follow the request.
	holdMargin = 30*time.Second + 2*time.Minute
)

// BackfillWith is Backfill for the console (Decisions 4, 5, 7 and 8 of docs/design/job-console.md, Decisions 1, 2
// and 6 of docs/design/console-run-lock.md): it goes over the selected keys, those of opt.Job when set, in
// order. It takes no run lease: a run is refused only by a run of the same job. Per key: a present key without
// Force is already_present; a key held before its slot is not_due (with DueAt); a present key with Force is
// re-run bare (no run row, no mark, under the job's run bound); a key with a live run, or whose job another run
// holds (reason job_running), is lease_held; any other key takes the ordinary run once under its own run
// bound. Before every key after the first the context and opt.Hold are checked; the keys left are
// not_reached. A dataset with no key on the day is RefusedNoKey. When the runs of a job have ended, the
// dependents of that job whose slot has passed and that have not run for the day are run and waited for.
func (r *reconciler) BackfillWith(
	ctx context.Context, day contracts.Day, datasets []string, opt runner.BackfillOptions,
) (res runner.BackfillResult, err error) {
	defer r.board.hold()()
	defer r.settled.forget(day)
	ctx = r.ledgerCheck(ctx)
	r.recordRun(ctx, opt.Job, sourceConsole, 0, func(rr *reconciler, c context.Context) string {
		res, err = rr.backfillWith(c, day, datasets, opt)
		return outcomeOf(c, notReachedIn(res), err != nil || failedIn(res))
	})
	return res, err
}

// notReachedIn reports whether the call left a key not reached: it was cut.
func notReachedIn(res runner.BackfillResult) bool {
	for _, l := range res.Keys {
		if l.Group == runner.GroupNotReached {
			return true
		}
	}
	return false
}

// failedIn reports whether a key of the call ended with an error code.
func failedIn(res runner.BackfillResult) bool {
	for _, l := range res.Keys {
		if l.ErrorCode != "" {
			return true
		}
	}
	return false
}

// backfillWith is BackfillWith without the row of the run.
func (r *reconciler) backfillWith(
	ctx context.Context, day contracts.Day, datasets []string, opt runner.BackfillOptions,
) (res runner.BackfillResult, err error) {
	res = runner.BackfillResult{Day: day}
	stored, _, err := r.ledger.Expected(ctx, day)
	if err != nil {
		return res, err
	}
	if len(stored) == 0 {
		res.Refused = runner.RefusedNoPlan
		return res, nil
	}
	keys, p, sess, err := r.backfillPlan(ctx, day, stored, datasets)
	if errors.Is(err, errNoKey) {
		res.Refused = runner.RefusedNoKey
		return res, nil
	}
	if err != nil {
		return res, err
	}
	if opt.Job != "" {
		if err := r.claimKeys(ctx, day, p, opt.Job); err != nil {
			return res, err
		}
		keys = keysOfJob(keys, p, opt.Job)
	}
	if len(opt.Subjects) > 0 {
		keys = keysOfSubjects(keys, opt.Subjects)
	}
	noteTotal(ctx, len(keys))
	present, byKey, err := r.backfillState(ctx, day, p, keys, opt)
	if err != nil {
		return res, err
	}

	dc := newDayCtx(day, p, sess, true)
	// The keys run one after the other on one snapshot of each day; the dependents started at the end do not.
	dc.snaps = newDaySnaps(r)
	kctx := withDaySnaps(ctx, dc.snaps)
	var order []string
	ends := map[string]*jobEnd{}
	quiet := unanswered{}
	for i, k := range keys {
		if stop, why := r.mustStop(ctx, i, opt, p.job[k]); stop {
			r.notReached(&res, keys[i:], present, why)
			if why == reasonStopped {
				err = ctx.Err()
			}
			return res, err
		}
		id := p.job[k].ID()
		if r.skipSilent(&res, quiet, id, k, present) {
			continue
		}
		line, end, err := r.backfillOne(kctx, dc, k, byKey[k], present, opt)
		if line.Group != "" {
			res.Keys = append(res.Keys, line)
		}
		if err != nil {
			r.notReached(&res, keys[i+1:], present, reasonStopped)
			return res, err
		}
		noteKey(ctx, k)
		fillLists(&res, k, line)
		if quiet.note(id, line, end.missing) {
			r.logSilent(id, day, len(keysOfJob(keys[i+1:], p, id)))
		}
		order = mergeEnd(ends, order, id, end)
	}
	return res, r.triggerEnds(ctx, dc, order, ends)
}

// triggerEnds starts the dependents of the jobs whose runs ended, without the call's snapshots (they run beside
// each other and write), waits for them and returns the first error of theirs.
func (r *reconciler) triggerEnds(ctx context.Context, dc *dayCtx, order []string, ends map[string]*jobEnd) error {
	dc.snaps = nil
	tctx, stop := consoleCtx(ctx)
	defer stop()
	for _, id := range order {
		if e := ends[id]; e.ended() && ctx.Err() == nil {
			r.trigger(tctx, dc, id, !e.failed)
		}
	}
	dc.wg.Wait()
	return dc.firstErr()
}

// mergeEnd adds the end of a key to that of its job; a job's first end puts its id at the back of order.
func mergeEnd(ends map[string]*jobEnd, order []string, id string, end jobEnd) []string {
	if !end.ran {
		return order
	}
	if ends[id] == nil {
		ends[id] = &jobEnd{}
		order = append(order, id)
	}
	ends[id].merge(end)
	return order
}

// consoleCtx is the context of a console run: it outlives nothing of ctx but its cancel, which it tags
// errConsoleStop (a lost fence stays itself), and it is marked as a console key. stop releases it.
func consoleCtx(ctx context.Context) (context.Context, func()) {
	kctx, cancel := context.WithCancelCause(context.WithoutCancel(ctx))
	stopBridge := context.AfterFunc(ctx, func() {
		if cause := context.Cause(ctx); errors.Is(cause, shared.ErrFenceLost) {
			cancel(cause)
		}
		cancel(errConsoleStop) // no effect after the line above: the first cause stays
	})
	return context.WithValue(kctx, consoleKey{}, true), func() {
		stopBridge()
		cancel(nil)
	}
}

// keysOfJob keeps the keys whose job has the id.
func keysOfJob(keys []contracts.ExpectedKey, p plan, id string) []contracts.ExpectedKey {
	var out []contracts.ExpectedKey
	for _, k := range keys {
		if p.job[k].ID() == id {
			out = append(out, k)
		}
	}
	return out
}

// claimKeys gives the named ledger job the keys it plans that another job of the plan holds: the plan keeps one job
// for a key, and the instances of a job for two markets plan the same ones. A job whose Plan fails claims none.
func (r *reconciler) claimKeys(ctx context.Context, day contracts.Day, p plan, id string) error {
	for _, j := range r.jobs {
		if _, ledger := ledgeredOf(j); !ledger || j.ID() != id {
			continue
		}
		keys, _, err := planOf(ctx, j, day)
		if err != nil {
			return fmt.Errorf("plan %s: %w", id, err)
		}
		for _, k := range keys {
			if _, ok := p.job[k]; ok {
				p.job[k] = j
			}
		}
	}
	return nil
}

// keysOfSubjects keeps the keys whose subject is named.
func keysOfSubjects(keys []contracts.ExpectedKey, subjects []string) []contracts.ExpectedKey {
	var out []contracts.ExpectedKey
	for _, k := range keys {
		if slices.Contains(subjects, k.SubjectKey) {
			out = append(out, k)
		}
	}
	return out
}

// mustStop reports whether the call ends before key number i: the turn's context is done, or (after the
// first key) opt.Hold says a slot start lies inside the key's bound.
func (r *reconciler) mustStop(ctx context.Context, i int, opt runner.BackfillOptions, job contracts.Job) (bool, string) {
	if ctx.Err() != nil {
		return true, reasonStopped
	}
	if i > 0 && opt.Hold != nil {
		if _, _, held := opt.Hold(holdBound(job)); held {
			return true, reasonSlotNear
		}
	}
	return false, ""
}

// notReached adds a line for each key the call did not reach.
func (r *reconciler) notReached(res *runner.BackfillResult, keys []contracts.ExpectedKey, present map[contracts.ExpectedKey]store.PresentStatus, why string) {
	for _, k := range keys {
		res.Keys = append(res.Keys, runner.KeyRun{Key: k, Group: runner.GroupNotReached, ReasonCode: why, Mark: string(present[k])})
	}
}

// fillLists keeps the six lists of Backfill for the line of k.
func fillLists(res *runner.BackfillResult, k contracts.ExpectedKey, line runner.KeyRun) {
	switch line.Group {
	case runner.GroupAlreadyPresent, runner.GroupRerun:
		if line.Group == runner.GroupAlreadyPresent && store.PresentStatus(line.Mark) == store.StatusNoValue {
			res.Absent = append(res.Absent, k)
			return
		}
		res.AlreadyPresent = append(res.AlreadyPresent, k)
	case runner.GroupRan:
		switch store.PresentStatus(line.Mark) {
		case store.StatusPresent:
			res.Filled = append(res.Filled, k)
		case store.StatusNoValue:
			res.Absent = append(res.Absent, k)
		default:
			res.Missing = append(res.Missing, k)
		}
	default:
		res.Missing = append(res.Missing, k)
	}
}

// backfillOne handles one key in the order of Decision 4 and returns its line and how the run of its job
// ended. A job another run holds gives a lease_held line with the reason job_running and no run; a job with
// an upstream that is not ok runs anyway with the reason upstream_missing on its line and its row.
func (r *reconciler) backfillOne(
	ctx context.Context, dc *dayCtx, k contracts.ExpectedKey,
	runs []store.Run, present map[contracts.ExpectedKey]store.PresentStatus, opt runner.BackfillOptions,
) (runner.KeyRun, jobEnd, error) {
	job, day := dc.p.job[k], dc.day
	mark := string(present[k])
	line := runner.KeyRun{Key: k, Mark: mark}
	var end jobEnd
	isPresent := present[k] == store.StatusPresent
	if reason, skip := skipKey(present[k], opt); skip {
		line.Group, line.ReasonCode = runner.GroupAlreadyPresent, reason
		return line, end, nil
	}

	kctx, stop := consoleCtx(ctx)
	defer stop()
	busy := func() (runner.KeyRun, jobEnd, error) {
		return runner.KeyRun{Key: k, Mark: mark, Group: runner.GroupLeaseHeld, ReasonCode: reasonJobRunning}, jobEnd{}, nil
	}

	upMark, err := r.upstreamMark(ctx, dc, job)
	if err != nil {
		return line, end, err
	}
	if isPresent {
		line.Group = runner.GroupRerun
		missing, ok := r.bareRun(kctx, job, day, k, &line)
		if !ok {
			return busy()
		}
		switch line.ReasonCode {
		case reasonStopped, reasonBareCut:
			end = jobEnd{ran: true, cut: true}
		default:
			end = jobEnd{ran: true, failed: line.ErrorCode != "", missing: missing}
		}
		if upMark != "" {
			line.ReasonCode = upMark
		}
		return line, end, nil
	}
	closeAt, err := r.closeOf(ctx, k.DatasetID, day)
	if err != nil {
		return line, end, err
	}
	live, err := r.closeExpired(ctx, runs, r.clk.Now())
	if err != nil {
		return line, end, err
	}
	if live {
		line.Group = runner.GroupLeaseHeld
		return line, end, nil
	}
	reason := reasonBackfill
	if upMark != "" {
		reason = upMark
	}
	rec, status, err := r.runMissingKey(kctx, job, day, k, len(runs)+1, closeAt, reason)
	if errors.Is(err, errJobBusy) {
		return busy()
	}
	line = ranLine(line, rec, status, len(runs)+1)
	if line.Group == runner.GroupNotReached || line.Group == runner.GroupUnfillable {
		return line, end, err // the job was not run: no run of it ended
	}
	if err == nil {
		end.add(rec)
	}
	return line, end, err
}

// skipKey reports whether a key with the mark is left as it is, and the reason its line takes. A present key runs
// only with Force. A key the source confirmed has no value runs only when the call names keys or forces.
func skipKey(mark store.PresentStatus, opt runner.BackfillOptions) (reason string, skip bool) {
	switch {
	case opt.Force:
		return "", false
	case mark == store.StatusPresent:
		return "", true
	case mark == store.StatusNoValue && len(opt.Subjects) == 0:
		return reasonNoValue, true
	}
	return "", false
}

// bareRun re-runs a present key through job.Run under the job's try-lock and a timeout of the job's run
// bound and writes nothing: no run row, no mark. The line takes the counts, the kind of the job's error (a
// NoValue error is the reason no_value) and, for a cut at the bound, the reason cut_at_bound. It reports
// false as its second result, having run nothing, when the job is locked; the first result tells that the
// job's error is a retryable one of a missing input.
func (r *reconciler) bareRun(
	ctx context.Context, job contracts.Job, day contracts.Day, k contracts.ExpectedKey, line *runner.KeyRun,
) (missing, ran bool) {
	unlock, ok := r.locks.TryLock(job.ID())
	if !ok {
		return false, false
	}
	defer unlock()
	bctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cut := r.fclk.AfterFunc(runBound(job), cancel)
	defer cut.Stop()
	out := job.Run(bctx, day, []contracts.ExpectedKey{k})
	line.Returned, line.Usable = out.Returned, out.Usable
	switch {
	case ctx.Err() != nil:
		line.ReasonCode = reasonStopped
	case bctx.Err() != nil:
		line.ReasonCode = reasonBareCut
	case out.Err != nil && out.Err.Kind() == contracts.NoValue:
		line.ReasonCode = reasonNoValue
	case out.Err != nil:
		line.ErrorCode = errorCodeOf(out.Err)
		missing = isMissingInput(out.Err)
	}
	return missing, true
}

// runMissingKey is the ordinary run of a missing key under the job's try-lock (errJobBusy when it is
// locked): one call of backfillKey with reason (reasonBackfill, or reasonUpstreamMissing) whose
// deadline is now plus the job's own run bound, never the scheduler's deadline.
func (r *reconciler) runMissingKey(
	ctx context.Context, job contracts.Job, day contracts.Day, k contracts.ExpectedKey, seq int, closeAt time.Time, reason string,
) (store.Run, store.PresentStatus, error) {
	unlock, ok := r.locks.TryLock(job.ID())
	if !ok {
		return store.Run{}, "", errJobBusy
	}
	defer unlock()
	return r.backfillKey(ctx, job, day, k, seq, closeAt, r.clk.Now().Add(runBound(job)), reason)
}

// ranLine fills the line of a key that went through the key runner: ran, or unfillable (not run, so no stop count
// reads it as a ran line).
func ranLine(line runner.KeyRun, rec store.Run, status store.PresentStatus, attempt int) runner.KeyRun {
	line.Group = runner.GroupRan
	if rec.ReasonCode == reasonInputWaiting {
		line.Group, line.ReasonCode = runner.GroupNotReached, reasonInputWaiting
		return line
	}
	if unfillableReason(rec.ReasonCode) {
		line.Group = runner.GroupUnfillable
	}
	line.Mark = string(status)
	line.Status, line.ErrorCode, line.ReasonCode = string(rec.Status), rec.ErrorCode, rec.ReasonCode
	line.Returned, line.Usable, line.Attempt = rec.ReturnedN, rec.UsableN, attempt
	return line
}
