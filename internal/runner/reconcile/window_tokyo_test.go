package reconcile

import (
	"context"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// tokyoCalendars: 2026-07-14 is a session of both (New York closes 20:00Z in summer, Tokyo 06:30Z), 2026-11-25 is a
// session of both (New York closes 21:00Z), 2026-11-26 is a Tokyo session and a New York holiday and 2026-11-27 is a
// New York session and a Tokyo holiday.
func tokyoCalendars() multiCal {
	return multiCal{rows: map[string][]clock.Session{
		"XNYS": {
			sessOf("XNYS", "2026-07-14", "2026-07-14T13:30:00Z", "2026-07-14T20:00:00Z"),
			sessOf("XNYS", "2026-11-25", "2026-11-25T14:30:00Z", "2026-11-25T21:00:00Z"),
			sessOf("XNYS", "2026-11-27", "2026-11-27T14:30:00Z", "2026-11-27T18:00:00Z"),
		},
		"XTKS": {
			sessOf("XTKS", "2026-07-14", "2026-07-14T00:00:00Z", "2026-07-14T06:30:00Z"),
			sessOf("XTKS", "2026-11-25", "2026-11-25T00:00:00Z", "2026-11-25T06:30:00Z"),
			sessOf("XTKS", "2026-11-26", "2026-11-26T00:00:00Z", "2026-11-26T06:30:00Z"),
		},
	}}
}

// tokyoJob is a Tokyo instance as the wiring builds it: scheduled on XTKS after the close, no window of its own.
func tokyoJob(id string, keys ...contracts.ExpectedKey) scheduledJob {
	return scheduledJob{fakeJob: &fakeJob{id: id, keys: keys}, calendarID: "XTKS", anchor: "session_close", zone: "Asia/Tokyo", offset: 10 * time.Minute}
}

func TestSharedDatasetWindowTakesLatestClose(t *testing.T) {
	// covers: A4
	t.Parallel()
	us := contracts.ExpectedKey{DatasetID: "ds", SubjectKey: "m"}
	for name, jpSubject := range map[string]string{"tokyo key sorts first": "a", "tokyo key sorts last": "z"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			led := newLedger()
			led.cursor = store.Cursor{Day: "2026-07-13"}
			usJob := &fakeJob{id: "us", keys: []contracts.ExpectedKey{us}}
			jp := tokyoJob("jp", contracts.ExpectedKey{DatasetID: "ds", SubjectKey: jpSubject})
			clk := clockwork.NewFakeClockAt(utc("2026-07-14T12:00:00Z"))
			r := New(led, tokyoCalendars(), clk, []contracts.Job{usJob, jp})
			if err := r.Reconcile(context.Background(), "2026-07-14"); err != nil {
				t.Fatal(err)
			}
			w := led.windows["ds|2026-07-14"]
			// 15:30 JST + 14h30m = 06:00 JST next day = 21:00Z, later than the 20:00Z New York close.
			if want := utc("2026-07-14T21:00:00Z"); !w.CloseAt.Equal(want) {
				t.Fatalf("close = %v, want %v", w.CloseAt, want)
			}
		})
	}
}

func TestJPAfterCloseRunRetries(t *testing.T) {
	// covers: A3
	t.Parallel()
	ctx := context.Background()
	led := newLedger()
	led.cursor = store.Cursor{Day: "2026-11-25"}
	jp := tokyoJob("jp", contracts.ExpectedKey{DatasetID: "ds", SubjectKey: "a"})
	jp.results = map[contracts.ExpectedKey]contracts.JobResult{{DatasetID: "ds", SubjectKey: "a"}: {Err: kindErr{kind: contracts.Retryable}}}
	// 2026-11-26 is a New York holiday; the clock is after the Tokyo close.
	clk := clockwork.NewFakeClockAt(utc("2026-11-26T07:00:00Z"))
	r := New(led, tokyoCalendars(), clk, []contracts.Job{jp})
	for range 3 {
		if err := r.Reconcile(ctx, "2026-11-26"); err != nil {
			t.Fatal(err)
		}
	}
	if calls := len(jp.calls); calls != 3 {
		t.Fatalf("runs after the Tokyo close = %d, want 3 retries", calls)
	}
}
