package reconcile

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/shared"
	"github.com/andrewrong/optdesk/internal/store"
)

// orderedJob is a fakeJob that runs after other jobs, with a window that closes closeAfter after the session.
type orderedJob struct {
	*fakeJob
	after      []string
	closeAfter time.Duration
}

func (j orderedJob) Rules() runner.JobRules {
	return runner.JobRules{After: j.after, Window: &runner.WindowRule{CalendarID: "XNYS", CloseOffset: j.closeAfter}}
}

// upDown is an upstream "up" that answers empty and a downstream "down" that runs after it; both windows close
// 24 hours after the session close of the day, 2026-11-05T21:00Z.
func upDown() (up, down orderedJob) {
	up = orderedJob{fakeJob: &fakeJob{id: "up", keys: []contracts.ExpectedKey{keyA},
		results: map[contracts.ExpectedKey]contracts.JobResult{keyA: {}}}, closeAfter: 24 * time.Hour}
	down = orderedJob{fakeJob: &fakeJob{id: "down", keys: []contracts.ExpectedKey{keyC}}, after: []string{"up"}, closeAfter: 24 * time.Hour}
	return up, down
}

func TestWakeIgnoresKeyBlockedByUpstream(t *testing.T) {
	t.Parallel()
	// covers: A1
	up, down := upDown()
	led := bfSetup("2026-11-03")
	clk := clockwork.NewFakeClockAt(utc("2026-11-04T12:00:00Z"))
	rec := forceRec(led, clk, up, down)
	at, why := passAt(t, rec, clk, "2026-11-04T18:00:00Z")
	// The upstream is asked again six hours after its empty answer; the key it blocks asks for nothing.
	wantWake(t, at, why, "2026-11-05T00:00:00Z", "retry")
	if len(down.calls) != 0 {
		t.Fatalf("the blocked job ran: %v", down.calls)
	}
}

// countedJob counts the calls of Plan.
type countedJob struct {
	orderedJob
	plans *int
}

func (j countedJob) Plan(ctx context.Context, day contracts.Day) ([]contracts.ExpectedKey, string, error) {
	*j.plans++
	return j.orderedJob.Plan(ctx, day)
}

var keyOther = contracts.ExpectedKey{DatasetID: "other", SubjectKey: "o"}

// bystander is a job with nothing pending once its key is stored.
func bystander() countedJob {
	return countedJob{plans: new(int),
		fakeJob: &fakeJob{id: "bystander", keys: []contracts.ExpectedKey{keyOther}}, closeAfter: 24 * time.Hour}
}

// targetedAt moves the clock to at and makes the check the scheduler asks for when a wake-up falls due.
func targetedAt(t *testing.T, rec *reconciler, clk *clockwork.FakeClock, day contracts.Day, at string) *shared.Walk {
	t.Helper()
	clk.Advance(utc(at).Sub(clk.Now()))
	ctx, walk := shared.WithRequest(context.Background(), shared.Request{Targeted: true})
	if err := rec.Reconcile(ctx, day); err != nil {
		t.Fatal(err)
	}
	return walk
}

func TestPendingCheckTouchesOnlyDueJobAndDay(t *testing.T) {
	t.Parallel()
	// covers: A2
	g := newSettledRig(t, day4)
	other := bystander()
	g.rec.jobs = append(g.rec.jobs, other)
	g.pass(0)
	*other.plans, g.job.planned, g.led.touched = 0, nil, nil
	walk := targetedAt(t, g.rec, g.clk, today, "2026-11-06T16:15:00Z")
	if len(g.job.planned) == 0 || slices.ContainsFunc(g.job.planned, func(d contracts.Day) bool { return d != day4 }) {
		t.Fatalf("days planned = %v, want only %s", g.job.planned, day4)
	}
	if slices.ContainsFunc(g.led.touched, func(d contracts.Day) bool { return d != day4 }) {
		t.Fatalf("ledger days used = %v, want only %s", g.led.touched, day4)
	}
	if *other.plans != 0 {
		t.Fatalf("the job with nothing pending was planned %d times", *other.plans)
	}
	if got := walk.Jobs(); !slices.Equal(got, []string{"daily"}) {
		t.Fatalf("jobs checked = %v, want [daily]", got)
	}
}

func TestPendingCheckRunsDependentAfterUpstream(t *testing.T) {
	t.Parallel()
	// covers: A3
	up, down := upDown()
	other := bystander()
	led := bfSetup("2026-11-03")
	clk := clockwork.NewFakeClockAt(utc("2026-11-04T12:00:00Z"))
	rec := forceRec(led, clk, up, down, other)
	passAt(t, rec, clk, "2026-11-04T15:00:00Z")
	up.results, *other.plans = nil, 0
	targetedAt(t, rec, clk, bfDay, "2026-11-04T21:00:00Z")
	if got := led.present[bfDay][keyC]; got != store.StatusPresent {
		t.Fatalf("the dependent's key = %q after its upstream filled, want present", got)
	}
	if *other.plans != 0 {
		t.Fatalf("the job with nothing pending was planned %d times", *other.plans)
	}
}

func TestPendingCheckClosesKeyAtWindowClose(t *testing.T) {
	t.Parallel()
	// covers: A4
	bad := dueJob(keyA)
	bad.results = map[contracts.ExpectedKey]contracts.JobResult{keyA: {Err: kindErr{kind: contracts.Permanent}}}
	other := bystander()
	led := bfSetup("2026-11-03")
	clk := clockwork.NewFakeClockAt(utc("2026-11-04T12:00:00Z"))
	rec := forceRec(led, clk, bad, other)
	passAt(t, rec, clk, "2026-11-04T18:00:00Z")
	*other.plans = 0
	targetedAt(t, rec, clk, bfDay, "2026-11-04T21:00:00Z")
	if got := led.present[bfDay][keyA]; got != store.StatusNoValue {
		t.Fatalf("keyA = %q after the close, want no_value", got)
	}
	if *other.plans != 0 {
		t.Fatalf("the job with nothing pending was planned %d times", *other.plans)
	}
	if at, _, _ := rec.NextWake(); !at.IsZero() {
		t.Fatalf("NextWake = %v after the last key closed, want none", at)
	}
}

func TestPendingCheckAdvancesCursor(t *testing.T) {
	t.Parallel()
	// covers: A5
	g := newSettledRig(t, day4)
	g.pass(0)
	if got := g.led.cursor.Day; got != "2026-11-03" {
		t.Fatalf("cursor = %s while %s has a missing key", got, day4)
	}
	g.job.fail, g.job.planned = nil, nil
	targetedAt(t, g.rec, g.clk, today, "2026-11-06T16:15:00Z")
	wantSkipped(t, g.job.planned, today)
	if got := g.led.cursor.Day; got != today {
		t.Fatalf("cursor = %s, want %s", got, today)
	}
}

// keyAt is an orderedJob whose key falls due at an instant of its own.
type keyAt struct {
	orderedJob
	due time.Time
}

func (j keyAt) KeyDueAt(string, string) (time.Time, bool) { return j.due, true }

// A job planned beside a due one, but not due itself, is not put off by that check.
func TestPendingCheckKeepsTheRetryOfAJobNotDue(t *testing.T) {
	t.Parallel()
	early := keyAt{due: utc("2026-11-04T18:05:00Z"),
		fakeJob: &fakeJob{id: "early", keys: []contracts.ExpectedKey{keyA}}, closeAfter: 24 * time.Hour}
	failing := orderedJob{fakeJob: &fakeJob{id: "failing", keys: []contracts.ExpectedKey{keyC},
		results: map[contracts.ExpectedKey]contracts.JobResult{keyC: {Err: kindErr{kind: contracts.Retryable}}}}, closeAfter: 24 * time.Hour}
	last := orderedJob{fakeJob: &fakeJob{id: "last", keys: []contracts.ExpectedKey{keyOther}},
		after: []string{"early", "failing"}, closeAfter: 24 * time.Hour}
	led := bfSetup("2026-11-03")
	clk := clockwork.NewFakeClockAt(utc("2026-11-04T12:00:00Z"))
	rec := forceRec(led, clk, early, failing, last)
	at, why := passAt(t, rec, clk, "2026-11-04T18:00:00Z")
	wantWake(t, at, why, "2026-11-04T18:05:00Z", "due")
	targetedAt(t, rec, clk, bfDay, "2026-11-04T18:05:00Z")
	at, why, _ = rec.NextWake()
	wantWake(t, at, why, "2026-11-04T18:15:00Z", "retry")
}

// A check reports the earliest key it waits for.
func TestCheckReportsWhatItWaitsFor(t *testing.T) {
	t.Parallel()
	up, down := upDown()
	led := bfSetup("2026-11-03")
	clk := clockwork.NewFakeClockAt(utc("2026-11-04T18:00:00Z"))
	ctx, walk := shared.WithWalk(context.Background())
	if err := forceRec(led, clk, up, down).Reconcile(ctx, bfDay); err != nil {
		t.Fatal(err)
	}
	want := shared.Waiting{Job: "up", Day: bfDay, Dataset: "ds", Key: "a", Reason: "retry"}
	if got, ok := walk.Waiting(); !ok || got != want {
		t.Fatalf("waiting = %+v %v, want %+v", got, ok, want)
	}
}

// inputReader is an orderedJob whose keys read keys of other jobs, without running after them.
type inputReader struct {
	orderedJob
	in map[contracts.ExpectedKey][]contracts.ExpectedKey
}

func (j inputReader) Inputs(k contracts.ExpectedKey) []contracts.ExpectedKey { return j.in[k] }

func TestWakeIgnoresKeyBlockedByUpstreamInputOutsideAfter(t *testing.T) {
	t.Parallel()
	// covers: A1
	bars, _ := upDown()
	figures := inputReader{
		fakeJob: &fakeJob{id: "figures", keys: []contracts.ExpectedKey{keyC}}, closeAfter: 24 * time.Hour,
		in: map[contracts.ExpectedKey][]contracts.ExpectedKey{keyC: {keyA}},
	}
	led := bfSetup("2026-11-03")
	clk := clockwork.NewFakeClockAt(utc("2026-11-04T12:00:00Z"))
	rec := forceRec(led, clk, bars, figures)
	passAt(t, rec, clk, "2026-11-04T18:00:00Z")
	// A check of the reader alone, as after one of its slots, while its input waits for the retry at midnight.
	clk.Advance(utc("2026-11-04T18:15:00Z").Sub(clk.Now()))
	ctx, _ := shared.WithRequest(context.Background(), shared.Request{Targeted: true, Jobs: []string{"figures"}})
	if err := rec.Reconcile(ctx, bfDay); err != nil {
		t.Fatal(err)
	}
	at, why, _ := rec.NextWake()
	wantWake(t, at, why, "2026-11-05T00:00:00Z", "retry")
	bars.results = nil
	// The jobs of one check run side by side, so the reader may start only at the wake-up after the one that fills
	// its input.
	targetedAt(t, rec, clk, bfDay, "2026-11-05T00:00:00Z")
	targetedAt(t, rec, clk, bfDay, "2026-11-05T00:15:00Z")
	if got := led.present[bfDay][keyC]; got != store.StatusPresent {
		t.Fatalf("the reader's key = %q after its input filled, want present", got)
	}
}

// growingJob plans keyC only once its first key has run.
type growingJob struct{ orderedJob }

func (j growingJob) Plan(ctx context.Context, day contracts.Day) ([]contracts.ExpectedKey, string, error) {
	keys, hash, err := j.orderedJob.Plan(ctx, day)
	if len(j.calls) > 0 {
		keys, hash = append(slices.Clone(keys), keyC), hash+"+c"
	}
	return keys, hash, err
}

// A check that finds a new key says which job and key it waits for.
func TestCheckReportsTheNewKeyItWaitsFor(t *testing.T) {
	t.Parallel()
	job := growingJob{orderedJob{fakeJob: &fakeJob{id: "growing", keys: []contracts.ExpectedKey{keyA}}, closeAfter: 24 * time.Hour}}
	led := bfSetup("2026-11-03")
	clk := clockwork.NewFakeClockAt(utc("2026-11-04T18:00:00Z"))
	ctx, walk := shared.WithWalk(context.Background())
	if err := forceRec(led, clk, job).Reconcile(ctx, bfDay); err != nil {
		t.Fatal(err)
	}
	want := shared.Waiting{Job: "growing", Day: bfDay, Dataset: keyC.DatasetID, Key: keyC.SubjectKey, Reason: "retry"}
	if got, ok := walk.Waiting(); !ok || got != want {
		t.Fatalf("waiting = %+v %v, want %+v", got, ok, want)
	}
}
