package spotrefresh

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/jobs"
)

func (b *fakeBroker) dropLast(sym string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.last, sym)
}

// covers: A4
// TestSpotRefreshNoLastKeepsPreviousRow: a symbol that answers without a last price keeps the row it had, and the
// other symbols of the round are stored.
func TestSpotRefreshNoLastKeepsPreviousRow(t *testing.T) {
	t.Parallel()
	entries := []jobs.WatchEntry{
		entry("US", "STK", "AAA", "USD", 101),
		entry("US", "STK", "BBB", "USD", 102),
		entry("US", "STK", "CCC", "USD", 103),
	}
	r := newRig(t, "2026-12-09T15:00:20Z", entries, map[string]float64{"AAA": 10, "BBB": 20, "CCC": 30})
	if res := r.run(t, "us", "1000"); res.Err != nil {
		t.Fatalf("first run: %v", res.Err)
	}
	r.clk.set(at(t, "2026-12-09T15:01:20Z"))
	r.b.dropLast("BBB")
	r.b.setLast("AAA", 11)
	r.b.setLast("CCC", 31)
	res := r.run(t, "us", "1001")
	if res.Err != nil {
		t.Fatalf("second run: %v", res.Err)
	}
	for sym, want := range map[string]float64{"AAA": 11, "BBB": 20, "CCC": 31} {
		conid := map[string]string{"AAA": "101", "BBB": "102", "CCC": "103"}[sym]
		row, ok := r.w.row(int(r.res.ids[conid]))
		if !ok || row.Price != want {
			t.Errorf("%s row = %+v (found %v), want price %v", sym, row, ok, want)
		}
	}
	if res.Returned != 3 || res.Usable != 2 {
		t.Errorf("returned %d usable %d, want 3 asked and 2 stored", res.Returned, res.Usable)
	}
}
