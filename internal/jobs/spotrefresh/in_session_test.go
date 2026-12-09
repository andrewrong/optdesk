package spotrefresh

import (
	"reflect"
	"testing"

	"github.com/andrewrong/optdesk/internal/jobs"
)

// covers: A1
// TestSpotRefreshStoresEverySymbolInSession: at a refresh slot inside the session the job asks the broker for every
// stock and index of its market, once, and stores one row per symbol; the next slot overwrites the rows.
func TestSpotRefreshStoresEverySymbolInSession(t *testing.T) {
	t.Parallel()
	entries := []jobs.WatchEntry{
		entry("US", "STK", "AAA", "USD", 101),
		entry("US", "STK", "BBB", "USD", 102),
		entry("US", "IND", "SPX", "USD", 103),
		entry("JP", "STK", "7203", "JPY", 201),
	}
	r := newRig(t, "2026-12-09T15:00:20Z", entries, map[string]float64{"AAA": 10.5, "BBB": 20, "SPX": 6000.25, "7203": 3000})
	if !r.hasKey(t, "us", "1000") || !r.hasKey(t, "us", "1001") {
		t.Fatal("the plan of the US day has no key for 10:00 and 10:01 ET")
	}
	res := r.run(t, "us", "1000")
	if res.Err != nil {
		t.Fatalf("run: %v", res.Err)
	}
	if got, want := r.b.asked(), []string{"AAA", "BBB", "SPX"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("broker asked %v, want %v (the US symbols only)", got, want)
	}
	if res.Returned != 3 || res.Usable != 3 || r.w.count() != 3 {
		t.Fatalf("returned %d usable %d rows %d, want 3 each", res.Returned, res.Usable, r.w.count())
	}
	row, ok := r.w.row(int(r.res.ids["103"]))
	if !ok || row.Price != 6000.25 || row.Currency != "USD" || row.SessionDay.Format("2006-01-02") != testDay {
		t.Fatalf("SPX row = %+v (found %v), want price 6000.25 USD on %s", row, ok, testDay)
	}

	r.clk.set(at(t, "2026-12-09T15:01:20Z"))
	r.b.setLast("SPX", 6001.5)
	if res := r.run(t, "us", "1001"); res.Err != nil {
		t.Fatalf("second run: %v", res.Err)
	}
	row, _ = r.w.row(int(r.res.ids["103"]))
	if row.Price != 6001.5 || r.w.count() != 3 {
		t.Fatalf("after the next slot SPX = %v with %d rows, want 6001.5 and 3 rows", row.Price, r.w.count())
	}
}
