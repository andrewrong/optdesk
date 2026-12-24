package reconcile

import (
	"context"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// passAt moves the clock to at, reconciles the day and returns what NextWake then says.
func passAt(t *testing.T, rec *reconciler, clk *clockwork.FakeClock, at string) (time.Time, string) {
	t.Helper()
	clk.Advance(utc(at).Sub(clk.Now()))
	if err := rec.Reconcile(context.Background(), bfDay); err != nil {
		t.Fatal(err)
	}
	a, ok := any(rec).(interface {
		NextWake() (time.Time, string, bool)
	})
	if !ok {
		t.Fatal("the reconciler cannot say when to check next")
	}
	wake, reason, known := a.NextWake()
	if !known {
		t.Fatal("NextWake cannot tell after a Reconcile that succeeded")
	}
	return wake, reason
}

func wantWake(t *testing.T, at time.Time, reason, wantAt, wantReason string) {
	t.Helper()
	var want time.Time
	if wantAt != "" {
		want = utc(wantAt)
	}
	if !at.Equal(want) || reason != wantReason {
		t.Fatalf("NextWake = %v %q, want %v %q", at, reason, want, wantReason)
	}
}

func wakeSetup(job contracts.Job) (*spyLedger, *clockwork.FakeClock, *reconciler) {
	led := bfSetup("2026-11-03")
	clk := clockwork.NewFakeClockAt(utc("2026-11-04T12:00:00Z"))
	return led, clk, forceRec(led, clk, job)
}

func TestReconcileNextWakeKeyDue(t *testing.T) {
	t.Parallel()
	// covers: A3
	job := keyDueJob{scheduledJob: dueJob(keyA, keyC), due: map[string]time.Time{
		keyA.SubjectKey: utc("2026-11-04T14:00:00Z"),
		keyC.SubjectKey: utc("2026-11-04T14:30:00Z"),
	}}
	_, clk, rec := wakeSetup(job)
	at, why := passAt(t, rec, clk, "2026-11-04T13:50:00Z")
	wantWake(t, at, why, "2026-11-04T14:00:00Z", "due")
	at, why = passAt(t, rec, clk, "2026-11-04T14:00:00Z")
	wantWake(t, at, why, "2026-11-04T14:30:00Z", "due")
	at, why = passAt(t, rec, clk, "2026-11-04T14:30:00Z")
	wantWake(t, at, why, "", "")
}

func TestReconcileNextWakeWindowClose(t *testing.T) {
	t.Parallel()
	// covers: A4
	job := dueJob(keyA)
	// A permanent error before the close: no second run, the key waits for its window to close.
	job.results = map[contracts.ExpectedKey]contracts.JobResult{keyA: {Err: kindErr{kind: contracts.Permanent}}}
	led, clk, rec := wakeSetup(job)
	at, why := passAt(t, rec, clk, "2026-11-04T18:00:00Z")
	wantWake(t, at, why, "2026-11-04T21:00:00Z", "window_close")
	at, why = passAt(t, rec, clk, "2026-11-04T21:00:00Z")
	wantWake(t, at, why, "", "")
	if got := led.present[bfDay][keyA]; got != store.StatusNoValue {
		t.Fatalf("keyA = %q after the close, want no_value", got)
	}
}

func TestReconcileNextWakeRetries(t *testing.T) {
	t.Parallel()
	retryable := contracts.JobResult{Err: kindErr{kind: contracts.Retryable}}
	for _, tc := range []struct {
		name   string
		result contracts.JobResult
		passes []string // the instants of the passes
		wantAt string   // what the last pass asks for
		reason string
	}{
		{"a retryable failure", retryable, []string{"2026-11-04T18:00:00Z"}, "2026-11-04T18:15:00Z", "retry"},
		{"the cap of retries before the close leaves the close", retryable, []string{
			"2026-11-04T18:00:00Z", "2026-11-04T18:15:00Z", "2026-11-04T18:30:00Z",
			"2026-11-04T18:45:00Z", "2026-11-04T19:00:00Z", "2026-11-04T19:15:00Z",
		}, "2026-11-04T21:00:00Z", "window_close"},
		{"an empty answer held past the close", contracts.JobResult{}, []string{"2026-11-04T18:00:00Z"},
			"2026-11-04T21:00:00Z", "window_close"},
		{"a failed late run is closed by the next pass", retryable, []string{"2026-11-04T18:00:00Z", "2026-11-04T21:00:00Z"},
			"2026-11-04T21:15:00Z", "retry"},
		{"nothing is retried once the late run is closed", retryable, []string{
			"2026-11-04T18:00:00Z", "2026-11-04T21:00:00Z", "2026-11-04T21:15:00Z",
		}, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			job := dueJob(keyA)
			job.results = map[contracts.ExpectedKey]contracts.JobResult{keyA: tc.result}
			_, clk, rec := wakeSetup(job)
			var at time.Time
			var why string
			for _, p := range tc.passes {
				at, why = passAt(t, rec, clk, p)
			}
			wantWake(t, at, why, tc.wantAt, tc.reason)
		})
	}
}

// A key that waits for an input asks for no retry of its own: the input wakes the check.
func TestReconcileNextWakeWaitingKey(t *testing.T) {
	t.Parallel()
	in := dueJob(keyA)
	in.results = map[contracts.ExpectedKey]contracts.JobResult{keyA: {Err: kindErr{kind: contracts.Permanent}}}
	out := inputJob{fakeJob: &fakeJob{id: "out", keys: []contracts.ExpectedKey{keyC}}, in: map[contracts.ExpectedKey][]contracts.ExpectedKey{keyC: {keyA}}}
	led := bfSetup("2026-11-03")
	clk := clockwork.NewFakeClockAt(utc("2026-11-04T12:00:00Z"))
	rec := forceRec(led, clk, in, out)
	at, why := passAt(t, rec, clk, "2026-11-04T18:00:00Z")
	wantWake(t, at, why, "2026-11-04T21:00:00Z", "window_close")
}

// flakyPlanJob is a fakeJob whose first Plan fails.
type flakyPlanJob struct {
	*fakeJob
	failed *bool
}

func (j flakyPlanJob) Plan(ctx context.Context, day contracts.Day) ([]contracts.ExpectedKey, string, error) {
	if !*j.failed {
		*j.failed = true
		return nil, "", kindErr{kind: contracts.Retryable}
	}
	return j.fakeJob.Plan(ctx, day)
}

// A job whose Plan failed is asked again after 15 minutes, although every key that was planned is marked.
func TestReconcileNextWakePlanFailed(t *testing.T) {
	t.Parallel()
	// covers: A5
	bad := flakyPlanJob{fakeJob: &fakeJob{id: "flaky", keys: []contracts.ExpectedKey{keyA}}, failed: new(bool)}
	good := &fakeJob{id: "good", keys: []contracts.ExpectedKey{keyC}}
	led := bfSetup("2026-11-03")
	clk := clockwork.NewFakeClockAt(utc("2026-11-04T12:00:00Z"))
	rec := forceRec(led, clk, bad, good)
	at, why := passAt(t, rec, clk, "2026-11-04T18:00:00Z")
	wantWake(t, at, why, "2026-11-04T18:15:00Z", "retry")
	at, why = passAt(t, rec, clk, "2026-11-04T18:15:00Z")
	wantWake(t, at, why, "", "")
	if got := led.present[bfDay][keyA]; got != store.StatusPresent {
		t.Fatalf("keyA = %q after the retry, want present", got)
	}
}

// A Plan that still fails when the window of the job has closed asks for no retry and holds no day.
func TestReconcileNextWakePlanFailedAfterClose(t *testing.T) {
	t.Parallel()
	bad, good := badAndGoodJobs()
	led := bfSetup("2026-11-03")
	clk := clockwork.NewFakeClockAt(utc("2026-11-04T12:00:00Z"))
	rec := forceRec(led, clk, bad, good)
	at, why := passAt(t, rec, clk, "2026-11-04T21:00:00Z")
	wantWake(t, at, why, "", "")
	if led.cursor.Day != bfDay {
		t.Fatalf("cursor = %q, want %q", led.cursor.Day, bfDay)
	}
}

// lateKeysJob is a fakeJob that plans no key until upstream has run, as the option open pull does before the
// day's plan is stored.
type lateKeysJob struct {
	*fakeJob
	upstream *fakeJob
}

func (j lateKeysJob) Plan(ctx context.Context, day contracts.Day) ([]contracts.ExpectedKey, string, error) {
	j.upstream.mu.Lock()
	ran := len(j.upstream.calls) > 0
	j.upstream.mu.Unlock()
	if !ran {
		return nil, "", nil
	}
	return j.fakeJob.Plan(ctx, day)
}

// A key that the runs of a pass bring up is checked 15 minutes later, and its day is not done.
func TestReconcileNextWakeKeysAfterRuns(t *testing.T) {
	t.Parallel()
	// covers: A2
	up := &fakeJob{id: "plan", keys: []contracts.ExpectedKey{keyA}}
	pull := lateKeysJob{fakeJob: &fakeJob{id: "pull", keys: []contracts.ExpectedKey{keyC}}, upstream: up}
	led := bfSetup("2026-11-03")
	clk := clockwork.NewFakeClockAt(utc("2026-11-04T12:00:00Z"))
	rec := forceRec(led, clk, up, pull)
	at, why := passAt(t, rec, clk, "2026-11-04T18:00:00Z")
	wantWake(t, at, why, "2026-11-04T18:15:00Z", "retry")
	if led.cursor.Day != "2026-11-03" {
		t.Fatalf("cursor = %q, want it held before %q", led.cursor.Day, bfDay)
	}
	at, why = passAt(t, rec, clk, "2026-11-04T18:15:00Z")
	wantWake(t, at, why, "", "")
	if got := led.present[bfDay][keyC]; got != store.StatusPresent {
		t.Fatalf("keyC = %q after the next pass, want present", got)
	}
}
