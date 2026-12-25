package today_page_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/pages/today_page"
)

func companies(cs ...today_page.Company) today_page.Input {
	return today_page.Input{Companies: func(context.Context) ([]today_page.Company, error) { return cs, nil }}
}

// covers: A3
func TestTodayCompanyChanges(t *testing.T) {
	t.Parallel()
	v := build(t, companies(
		today_page.Company{Key: "earn-late", Held: true, Earnings: "2027-01-27", FiveDay: new(6.0)},
		today_page.Company{Key: "stale", Stale: true, Valued: "2026-11-10", Report: "2026-12-09", Held: true, Earnings: "2027-01-02"},
		today_page.Company{Key: "move-small", FiveDay: new(-11.6), Held: true, Earnings: "2027-01-03"},
		today_page.Company{Key: "move-big", FiveDay: new(25.3), Stale: true},
		today_page.Company{Key: "quiet", FiveDay: new(9.99), Held: true, Earnings: "2027-03-01"},
		today_page.Company{Key: "not-held", Earnings: "2027-01-02"},
		today_page.Company{Key: "earn-soon", Held: true, Earnings: "2027-01-14"},
		today_page.Company{Key: "earn-35", Held: true, Earnings: "2027-01-29"},
		today_page.Company{Key: "earn-last", Held: true, Earnings: "2027-01-28"},
	))
	var keys []string
	for _, r := range v.Company.Changes.Rows {
		keys = append(keys, r.Key)
	}
	// big moves, then old valuations, then reports by date; each once, six at most
	want := []string{"move-big", "move-small", "stale", "earn-soon", "earn-late", "earn-last"}
	if !slices.Equal(keys, want) {
		t.Fatalf("rows %v, want %v", keys, want)
	}
	if what := v.Company.Changes.Rows[1].What; !strings.Contains(what, "跌 11.6%") || !strings.Contains(what, "1 月 3 日发财报") {
		t.Errorf("a company with two changes says both: %q", what)
	}
}

// covers: A4
func TestTodayNearestBuyZone(t *testing.T) {
	t.Parallel()
	firm := func(key string, closePrice float64) today_page.Company {
		return today_page.Company{Key: key, Name: key, Close: closePrice, Valued: "2026-11-01",
			Lines: &today_page.Lines{BuyHigh: 90, FairLow: 95, FairHigh: 120, Trim: 150}}
	}
	// a fall of 10%, 40%, 25%, 0% (inside the zone), 50% and 5.3%; one company has no valuation
	v := build(t, companies(firm("ten", 100), firm("forty", 150), firm("quarter", 120), firm("in", 85),
		firm("half", 180), firm("five", 95), today_page.Company{Key: "none", Close: 1}))
	var got []string
	for _, r := range v.Company.Nearest.Rows {
		got = append(got, r.Key+" "+r.Distance)
	}
	want := []string{"in 已进买入区", "five 再跌 5.3%", "ten 再跌 10.0%", "quarter 再跌 25.0%"}
	if !slices.Equal(got, want) {
		t.Fatalf("nearest %q, want %q", got, want)
	}
}
