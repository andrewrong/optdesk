package reconcile

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/shared"
	"github.com/andrewrong/optdesk/internal/store"
)

// onceFailingJob plans keyB on day5; the call number failOn of Plan for day5 fails. With afterDaily it
// plans keyB only once keyA of day5 is stored, so the first call that can answer it is the one after the runs.
type onceFailingJob struct {
	led        *fakeLedger
	failOn     int
	afterDaily bool
	mu         sync.Mutex
	calls      int
}

func (j *onceFailingJob) ID() string { return "flaky" }

func (j *onceFailingJob) Plan(ctx context.Context, d contracts.Day) ([]contracts.ExpectedKey, string, error) {
	if d != day5 {
		return nil, "none", nil
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.calls++
	if j.calls == j.failOn {
		return nil, "", errors.New("plan failed")
	}
	present, err := j.led.Present(ctx, d)
	if _, stored := present[keyA]; err != nil || (j.afterDaily && !stored) {
		return nil, "none", err
	}
	return []contracts.ExpectedKey{keyB}, "plan-b", nil
}

func (j *onceFailingJob) Run(context.Context, contracts.Day, []contracts.ExpectedKey) contracts.JobResult {
	return contracts.JobResult{Returned: 1, Usable: 1}
}

func TestReconcileSkipKeepsCursorRuleAfterPlanFailure(t *testing.T) {
	t.Parallel()
	// covers: A5
	for _, tc := range []struct {
		name       string
		failOn     int
		afterDaily bool
		stored     bool // keyA of day5 is stored before the first check, so nothing of day5 runs in it
	}{
		{"plan of the check", 1, false, true},
		{"plan after the runs", 2, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			led := newLedger()
			led.cursor = store.Cursor{Day: "2026-11-03"}
			// A run that is still going on holds the cursor on day4.
			held := store.Run{ID: "held", Day: day4, Key: keyA, Status: store.RunRunning, LeaseUntil: utc("2026-11-09T00:00:00Z")}
			if err := led.RecordRun(ctx, held); err != nil {
				t.Fatal(err)
			}
			if tc.stored {
				if err := led.MarkPresent(ctx, day5, keyA, store.StatusPresent); err != nil {
					t.Fatal(err)
				}
			}
			var cal fakeCalendar
			for _, d := range []contracts.Day{day4, day5, today} {
				cal.sessions = append(cal.sessions, clock.Session{CalendarID: "XNYS", Day: d, IsSession: true,
					OpenAt: utc(string(d) + "T14:30:00Z"), CloseAt: utc(string(d) + "T15:00:00Z")})
			}
			clk := clockwork.NewFakeClockAt(utc("2026-11-06T16:00:00Z")) // every window has closed
			jobs := []contracts.Job{&dayJob{}, &onceFailingJob{led: led, failOn: tc.failOn, afterDaily: tc.afterDaily}}
			rec := newReconciler(led, nil, cal, clk, jobs, runner.WindowRule{CalendarID: "XNYS"}, nil)
			pass := func() {
				t.Helper()
				if err := rec.Reconcile(ctx, today); err != nil {
					t.Fatal(err)
				}
				clk.Advance(15 * time.Minute)
			}
			pass()
			if tc.afterDaily {
				// The check the scheduler asks for once runs have stored data plans the day again.
				woken, _ := shared.WithRequest(ctx, shared.Request{Targeted: true, Woken: true})
				if err := rec.Reconcile(woken, today); err != nil {
					t.Fatal(err)
				}
			}
			pass()
			if got := led.present[day5][keyB]; got != store.StatusPresent {
				t.Fatalf("keyB of %s = %q after the Plan recovered, want present", day5, got)
			}
			held.Status, held.FinishedAt = store.RunDone, clk.Now()
			if err := led.RecordRun(ctx, held); err != nil {
				t.Fatal(err)
			}
			if err := led.MarkPresent(ctx, day4, keyA, store.StatusPresent); err != nil {
				t.Fatal(err)
			}
			pass()
			if got := led.cursor.Day; got != today {
				t.Fatalf("cursor = %s, want %s", got, today)
			}
		})
	}
}
