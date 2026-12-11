package reconcile

import (
	"context"
	"testing"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

func TestNonTokyoWindowsNotShortened(t *testing.T) {
	t.Parallel()
	for day, wantUS := range map[contracts.Day]string{"2026-07-14": "2026-07-14T20:00:00Z", "2026-11-25": "2026-11-25T21:00:00Z"} {
		t.Run(string(day), func(t *testing.T) {
			t.Parallel()
			led := newLedger()
			prev := contracts.Day("2026-07-13")
			if day == "2026-11-25" {
				prev = "2026-11-24"
			}
			led.cursor = store.Cursor{Day: prev}
			usJob := &fakeJob{id: "us", keys: []contracts.ExpectedKey{{DatasetID: "us_only", SubjectKey: "a"}}}
			shared := &fakeJob{id: "us2", keys: []contracts.ExpectedKey{{DatasetID: "shared", SubjectKey: "a"}}}
			jp := tokyoJob("jp", contracts.ExpectedKey{DatasetID: "shared", SubjectKey: "b"})
			clk := clockwork.NewFakeClockAt(utc(string(day) + "T23:00:00Z"))
			r := New(led, tokyoCalendars(), clk, []contracts.Job{usJob, shared, jp})
			if err := r.Reconcile(context.Background(), day); err != nil {
				t.Fatal(err)
			}
			if got := led.windows["us_only|"+string(day)].CloseAt; !got.Equal(utc(wantUS)) {
				t.Fatalf("US window close = %v, want %v", got, wantUS)
			}
			if got := led.windows["shared|"+string(day)].CloseAt; got.Before(utc(wantUS)) {
				t.Fatalf("shared window close = %v, earlier than the New York close %v", got, wantUS)
			}
		})
	}
}
