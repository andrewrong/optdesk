package reconcile

import (
	"context"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner/shared"
	"github.com/andrewrong/optdesk/internal/store"
)

func TestPassPlansJobDayOnceWhenRunsStoreData(t *testing.T) {
	t.Parallel()
	// covers: A5
	writer := countedJob{plans: new(int),
		fakeJob: &fakeJob{id: "writer", keys: []contracts.ExpectedKey{keyA}}, closeAfter: 24 * time.Hour}
	other := bystander()
	led := bfSetup("2026-11-03")
	clk := clockwork.NewFakeClockAt(utc("2026-11-04T12:00:00Z"))
	rec := forceRec(led, clk, writer, other)
	passAt(t, rec, clk, "2026-11-04T18:00:00Z")
	if *writer.plans != 1 || *other.plans != 1 {
		t.Fatalf("the full check planned writer %d, bystander %d times, want once each", *writer.plans, *other.plans)
	}
	*writer.plans, *other.plans = 0, 0
	targetedAt(t, rec, clk, bfDay, "2026-11-04T18:15:00Z")
	if *writer.plans > 1 || *other.plans > 1 {
		t.Fatalf("the targeted check planned writer %d, bystander %d times, want at most once", *writer.plans, *other.plans)
	}
}

// A key that a job plans only once a run has stored data is run by the next check, which the runs ask for.
func TestKeyPlannedAfterRunsIsRunByTheNextCheck(t *testing.T) {
	t.Parallel()
	// covers: A5
	plans := new(int)
	job := countedJob{plans: plans,
		fakeJob: &fakeJob{id: "growing", keys: []contracts.ExpectedKey{keyA}}, closeAfter: 24 * time.Hour}
	grows := growingCounted{job}
	led := bfSetup("2026-11-03")
	clk := clockwork.NewFakeClockAt(utc("2026-11-04T12:00:00Z"))
	rec := forceRec(led, clk, grows)
	passAt(t, rec, clk, "2026-11-04T18:00:00Z")
	if *plans != 1 || !rec.Woken() {
		t.Fatalf("planned %d times, woken %v, want once and a next check", *plans, rec.Woken())
	}
	*plans = 0
	wokenAt(t, rec, clk, "2026-11-04T18:00:01Z")
	if got := led.present[bfDay][keyC]; got != store.StatusPresent || *plans != 1 {
		t.Fatalf("new key = %q after %d plans, want present after one", got, *plans)
	}
	wokenAt(t, rec, clk, "2026-11-04T18:00:02Z")
	if rec.Woken() || len(job.calls) != 2 {
		t.Fatalf("woken %v, calls %v, want the two keys run once and no further check", rec.Woken(), job.calls)
	}
}

// growingCounted is a counted job that plans keyC only once its first key has run.
type growingCounted struct{ countedJob }

func (j growingCounted) Plan(ctx context.Context, day contracts.Day) ([]contracts.ExpectedKey, string, error) {
	*j.plans++
	return growingJob{j.orderedJob}.Plan(ctx, day)
}

// wokenAt moves the clock to at and makes the check the scheduler asks for when the reconciler wakes it.
func wokenAt(t *testing.T, rec *reconciler, clk *clockwork.FakeClock, at string) *shared.Walk {
	t.Helper()
	clk.Advance(utc(at).Sub(clk.Now()))
	ctx, walk := shared.WithRequest(context.Background(), shared.Request{Targeted: true, Woken: true})
	if err := rec.Reconcile(ctx, bfDay); err != nil {
		t.Fatal(err)
	}
	return walk
}
