package spotrefresh

import (
	"reflect"
	"testing"

	"github.com/andrewrong/optdesk/internal/jobs"
)

// covers: A6
// TestSpotRefreshMarketIsConfigOnly: the three markets of the test manifest, which differ only in calendar, zone and
// lunch break, refresh through the same code: each asks the symbols of its own market, at its own local slot, and
// stores them.
func TestSpotRefreshMarketIsConfigOnly(t *testing.T) {
	t.Parallel()
	eu := entry("EU", "STK", "SAP", "EUR", 301)
	eu.Contract.Exchange = "IBIS"
	entries := []jobs.WatchEntry{
		entry("US", "STK", "AAA", "USD", 101),
		entry("JP", "STK", "7203", "JPY", 201),
		eu,
	}
	last := map[string]float64{"AAA": 10, "7203": 3000, "SAP": 150}
	for _, c := range []struct {
		market, now, slot string
		asked             []string
		conid, ccy        string
		price             float64
	}{
		{"jp", "2026-12-09T01:00:20Z", "1000", []string{"7203"}, "201", "JPY", 3000},
		{"eu", "2026-12-09T10:00:20Z", "1100", []string{"SAP"}, "301", "EUR", 150},
		{"us", "2026-12-09T15:00:20Z", "1000", []string{"AAA"}, "101", "USD", 10},
	} {
		t.Run(c.market, func(t *testing.T) {
			t.Parallel()
			r := newRig(t, c.now, entries, last)
			if res := r.run(t, c.market, c.slot); res.Err != nil {
				t.Fatalf("run: %v", res.Err)
			}
			if got := r.b.asked(); !reflect.DeepEqual(got, c.asked) {
				t.Fatalf("asked %v, want %v", got, c.asked)
			}
			row, ok := r.w.row(int(r.res.ids[c.conid]))
			if !ok || row.Price != c.price || row.Currency != c.ccy {
				t.Fatalf("row = %+v (found %v), want %v %s", row, ok, c.price, c.ccy)
			}
		})
	}
}
