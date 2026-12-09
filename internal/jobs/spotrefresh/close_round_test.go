package spotrefresh

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/jobs"
)

// covers: A3
// TestSpotRefreshStoresCloseRound: one round after the session close stores the closing price, a later slot asks
// nothing, and the row stays as the close round left it.
func TestSpotRefreshStoresCloseRound(t *testing.T) {
	t.Parallel()
	entries := []jobs.WatchEntry{entry("US", "STK", "AAA", "USD", 101)}
	r := newRig(t, "2026-12-09T20:59:20Z", entries, map[string]float64{"AAA": 10})
	if res := r.run(t, "us", "1559"); res.Err != nil {
		t.Fatalf("last slot of the session: %v", res.Err)
	}
	if !r.hasKey(t, "us", "1601") {
		t.Fatal("the plan has no close round key at 16:01 ET (one minute after the close)")
	}
	r.clk.set(at(t, "2026-12-09T21:01:20Z"))
	r.b.setLast("AAA", 10.75)
	if res := r.run(t, "us", "1601"); res.Err != nil {
		t.Fatalf("close round: %v", res.Err)
	}
	row, ok := r.w.row(int(r.res.ids["101"]))
	if !ok || row.Price != 10.75 {
		t.Fatalf("row after the close round = %+v (found %v), want the close price 10.75", row, ok)
	}
	calls := r.b.callCount()
	r.clk.set(at(t, "2026-12-09T21:02:20Z"))
	r.b.setLast("AAA", 99)
	r.run(t, "us", "1602")
	row, _ = r.w.row(int(r.res.ids["101"]))
	if r.b.callCount() != calls || row.Price != 10.75 {
		t.Fatalf("a slot after the close round changed the cache: %d calls (was %d), price %v", r.b.callCount(), calls, row.Price)
	}
}
