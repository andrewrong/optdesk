package optionopen

import (
	"testing"
	"time"

	"github.com/jonboulle/clockwork"
)

// liveJob is what the runner reads of a job that reads live quotes (runner.Live).
type liveJob interface {
	LiveUntil(day, subjectKey string) (time.Time, bool)
}

func TestOptionOpenJPLateRunUnfillable(t *testing.T) {
	// covers: A6
	t.Parallel()
	// 2026-12-09 11:07 JST, after the stop_after 0930 of the manifest: the run of 08:05 was missed.
	late := time.Date(2026, 12, 9, 2, 7, 0, 0, time.UTC)
	j, ok := newPullJP(t, seed(1, 1), clockwork.NewFakeClockAt(late)).(liveJob)
	if !ok {
		t.Fatal("option_open_jp does not tell the runner until when a key can be filled")
	}
	until, known := j.LiveUntil("2026-12-09", "batch-001")
	if !known || !until.Equal(time.Date(2026, 12, 9, 0, 30, 0, 0, time.UTC)) {
		t.Fatalf("until = %v, %v, want 09:30 JST (00:30Z) of the day", until, known)
	}
	if !late.After(until) {
		t.Fatalf("a run at %v is not after %v", late, until)
	}
}

func TestOptionOpenLiveUntilIsStopAfterOfTheDay(t *testing.T) {
	t.Parallel()
	j, ok := newPull(t, seed(1, 1), newFake(100)).(liveJob)
	if !ok {
		t.Fatal("option_open does not tell the runner until when a key can be filled")
	}
	until, known := j.LiveUntil("2026-11-06", "batch-001")
	if !known || !until.Equal(time.Date(2026, 11, 6, 15, 30, 0, 0, time.UTC)) { // 10:30 ET
		t.Fatalf("until = %v, %v, want 10:30 ET of the day", until, known)
	}
}
