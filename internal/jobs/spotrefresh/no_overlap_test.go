package spotrefresh

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/jobs"
)

// covers: A5
// TestSpotRefreshNoOverlap: a slot that falls due while the round of the same market still runs is skipped: it asks
// the broker nothing, and the running round completes and stores its rows.
func TestSpotRefreshNoOverlap(t *testing.T) {
	t.Parallel()
	entries := []jobs.WatchEntry{entry("US", "STK", "AAA", "USD", 101), entry("US", "STK", "BBB", "USD", 102)}
	r := newRig(t, "2026-12-09T15:00:20Z", entries, map[string]float64{"AAA": 10, "BBB": 20})
	started, release := make(chan struct{}), make(chan struct{})
	r.b.enter = func() {
		select {
		case started <- struct{}{}:
			<-release
		default: // only the first call blocks
		}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		if res := r.run(t, "us", "1000"); res.Err != nil {
			t.Errorf("first round: %v", res.Err)
		}
	}()
	select {
	case <-started:
	case <-done:
		t.Fatal("the first round ended without holding a broker call")
	}
	r.clk.set(at(t, "2026-12-09T15:01:20Z"))
	r.run(t, "us", "1001")
	if n := r.b.callCount(); n != 1 {
		t.Errorf("%d broker calls while a round ran, want 1 (the second slot is skipped)", n)
	}
	close(release)
	<-done
	if r.w.count() != 2 {
		t.Errorf("%d rows after the first round, want 2", r.w.count())
	}
}
