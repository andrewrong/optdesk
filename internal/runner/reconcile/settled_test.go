package reconcile

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store"
)

// dayJob plans keyA on every day, records the planned days and fails retryably on the days of fail.
type dayJob struct {
	mu      sync.Mutex
	planned []contracts.Day
	fail    map[contracts.Day]bool
}

func (j *dayJob) ID() string { return "daily" }

func (j *dayJob) Plan(_ context.Context, d contracts.Day) ([]contracts.ExpectedKey, string, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.planned = append(j.planned, d)
	return []contracts.ExpectedKey{keyA}, "plan-1", nil
}

func (j *dayJob) Run(_ context.Context, d contracts.Day, _ []contracts.ExpectedKey) contracts.JobResult {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.fail[d] {
		return contracts.JobResult{Err: kindErr{kind: contracts.Retryable}}
	}
	return contracts.JobResult{Returned: 1, Usable: 1}
}

// readLedger records the days whose ledger is read or written.
type readLedger struct {
	*fakeLedger
	mu      sync.Mutex
	touched []contracts.Day
}

func (l *readLedger) touch(d contracts.Day) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.touched = append(l.touched, d)
}

func (l *readLedger) Expected(ctx context.Context, d contracts.Day) ([]contracts.ExpectedKey, string, error) {
	l.touch(d)
	return l.fakeLedger.Expected(ctx, d)
}

func (l *readLedger) Present(ctx context.Context, d contracts.Day) (map[contracts.ExpectedKey]store.PresentStatus, error) {
	l.touch(d)
	return l.fakeLedger.Present(ctx, d)
}

func (l *readLedger) Runs(ctx context.Context, d contracts.Day) ([]store.Run, error) {
	l.touch(d)
	return l.fakeLedger.Runs(ctx, d)
}

func (l *readLedger) Window(ctx context.Context, id string, d contracts.Day) (store.Window, error) {
	l.touch(d)
	return l.fakeLedger.Window(ctx, id, d)
}

func (l *readLedger) PutWindow(ctx context.Context, w store.Window) error {
	l.touch(w.Day)
	return l.fakeLedger.PutWindow(ctx, w)
}

const (
	day4  contracts.Day = "2026-11-04"
	day5  contracts.Day = "2026-11-05"
	today contracts.Day = "2026-11-06"
)

type settledRig struct {
	t   *testing.T
	job *dayJob
	led *readLedger
	clk *clockwork.FakeClock
	rec *reconciler
}

// newSettledRig has the cursor before day4 and a clock on today. The windows stay open for 100 hours, so a key
// of day4 that fails is still retryable; the keys of the days not in fail are stored by the first pass.
func newSettledRig(t *testing.T, fail ...contracts.Day) *settledRig {
	t.Helper()
	g := &settledRig{t: t, job: &dayJob{fail: map[contracts.Day]bool{}}, led: &readLedger{fakeLedger: newLedger()},
		clk: clockwork.NewFakeClockAt(utc("2026-11-06T16:00:00Z"))}
	for _, d := range fail {
		g.job.fail[d] = true
	}
	g.led.cursor = store.Cursor{Day: "2026-11-03"}
	g.rec = g.build()
	return g
}

func (g *settledRig) build() *reconciler {
	var cal fakeCalendar
	for _, d := range []contracts.Day{day4, day5, today} {
		cal.sessions = append(cal.sessions, clock.Session{CalendarID: "XNYS", Day: d, IsSession: true,
			OpenAt: utc(string(d) + "T14:30:00Z"), CloseAt: utc(string(d) + "T21:00:00Z")})
	}
	rule := runner.WindowRule{CalendarID: "XNYS", CloseOffset: 100 * time.Hour}
	return newReconciler(g.led, nil, cal, g.clk, []contracts.Job{g.job}, rule, nil)
}

// pass advances the clock by d, reconciles today and returns the days planned and the ledger days touched.
func (g *settledRig) pass(d time.Duration) (planned, touched []contracts.Day) {
	g.t.Helper()
	g.clk.Advance(d)
	g.job.planned, g.led.touched = nil, nil
	if err := g.rec.Reconcile(context.Background(), today); err != nil {
		g.t.Fatal(err)
	}
	return g.job.planned, g.led.touched
}

func wantSkipped(t *testing.T, planned []contracts.Day, d contracts.Day) {
	t.Helper()
	if slices.Contains(planned, d) {
		t.Fatalf("day %s was planned again: %v", d, planned)
	}
}

func wantChecked(t *testing.T, planned []contracts.Day, d contracts.Day) {
	t.Helper()
	if !slices.Contains(planned, d) {
		t.Fatalf("day %s was not checked: %v", d, planned)
	}
}

func TestReconcileSkipsSettledDay(t *testing.T) {
	t.Parallel()
	// covers: A1
	g := newSettledRig(t, day4) // day4 holds the cursor, so day5 is walked again
	planned, _ := g.pass(0)
	wantChecked(t, planned, day5)
	planned, touched := g.pass(15 * time.Minute)
	wantSkipped(t, planned, day5)
	if slices.Contains(touched, day5) {
		t.Fatalf("the ledger of %s was used: %v", day5, touched)
	}
	wantChecked(t, planned, today) // today is never skipped, though it is done
}

func TestReconcileKeepsDayWithRetryableKey(t *testing.T) {
	t.Parallel()
	// covers: A2
	g := newSettledRig(t, day4)
	g.pass(0)
	for range 3 {
		planned, _ := g.pass(15 * time.Minute)
		wantChecked(t, planned, day4)
		wantSkipped(t, planned, day5)
	}
}

func TestReconcileSkipKeepsCursorRule(t *testing.T) {
	t.Parallel()
	// covers: A5
	g := newSettledRig(t, day4)
	g.pass(0)
	planned, _ := g.pass(15 * time.Minute)
	wantSkipped(t, planned, day5)
	if got := g.led.cursor.Day; got != "2026-11-03" {
		t.Fatalf("cursor = %s while %s has a missing key", got, day4)
	}
	g.job.fail = nil
	planned, _ = g.pass(15 * time.Minute)
	wantSkipped(t, planned, day5)
	if got := g.led.cursor.Day; got != today {
		t.Fatalf("cursor = %s, want %s: the skipped %s counts as done", got, today, day5)
	}
}

func TestReconcileRecheckAfterBackfill(t *testing.T) {
	t.Parallel()
	// covers: A3
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		call func(*reconciler) error
	}{
		{"command", func(r *reconciler) error { _, err := r.Backfill(ctx, day5, nil); return err }},
		{"console", func(r *reconciler) error {
			_, err := r.BackfillWith(ctx, day5, nil, runner.BackfillOptions{Force: true})
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			g := newSettledRig(t, day4)
			g.pass(0)
			planned, _ := g.pass(15 * time.Minute)
			wantSkipped(t, planned, day5)
			if err := tc.call(g.rec); err != nil {
				t.Fatal(err)
			}
			planned, _ = g.pass(15 * time.Minute)
			wantChecked(t, planned, day5)
			planned, _ = g.pass(15 * time.Minute)
			wantSkipped(t, planned, day5)
		})
	}
}

func TestReconcileDailyPassClearsSettled(t *testing.T) {
	t.Parallel()
	// covers: A4
	g := newSettledRig(t, day4)
	g.pass(0)
	planned, _ := g.pass(15 * time.Minute)
	wantSkipped(t, planned, day5)
	planned, _ = g.pass(24 * time.Hour) // the first check of the next day is the full one
	wantChecked(t, planned, day5)
	planned, _ = g.pass(15 * time.Minute)
	wantSkipped(t, planned, day5)
	// A job enabled or disabled rebuilds the reconciler: it remembers nothing.
	g.rec = g.build()
	planned, _ = g.pass(15 * time.Minute)
	wantChecked(t, planned, day5)
}
