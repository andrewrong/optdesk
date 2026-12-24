package option_candidates_page

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/pages/shared"
	"github.com/andrewrong/optdesk/internal/store"
)

func priceConfig(price string, at time.Time, stale bool) Config {
	rows := []store.Candidate{tierPut(1, "ok", "85.00", "0.42")}
	rows[0].ComputedAt = time.Date(2026, 11, 9, 21, 5, 0, 0, time.UTC)
	res := resultOf(fitsVerdict(keyOf(rows, 0)))
	c := tierConfig(rows, &fakeTierer{res: res})
	c.CurrentPrice = func(context.Context, string) (shared.CurrentPrice, bool, error) {
		return shared.CurrentPrice{Price: price, At: at, Stale: stale}, true, nil
	}
	return c
}

func tiersJSON(t *testing.T, c Config) (*tiersView, []byte) {
	t.Helper()
	v := buildTiersOf(t, c)
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return v, b
}

// covers: A2
func TestCandidatesSpotRefreshKeepsSelection(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 11, 9, 20, 59, 0, 0, time.UTC)
	a, _ := tiersJSON(t, priceConfig("100", at, false))
	b, _ := tiersJSON(t, priceConfig("90", at, false))
	if a.Companies[0].SpotText == nil || *a.Companies[0].SpotText != "$100.00" || *b.Companies[0].SpotText != "$90.00" {
		t.Fatalf("strip spot = %v / %v, want the cached $100.00 / $90.00", a.Companies[0].SpotText, b.Companies[0].SpotText)
	}
	ra, rb := tierByID(a, "fits").Rows[0], tierByID(b, "fits").Rows[0]
	if ra.BelowSpot.Main != "15.4%" || rb.BelowSpot.Main != "6.0%" {
		t.Errorf("below_spot = %q / %q, want 15.4%% / 6.0%% from break-even 84.58", ra.BelowSpot.Main, rb.BelowSpot.Main)
	}
	if ra.ID != rb.ID || ra.Premium.Main != rb.Premium.Main || *ra.Premium.Sub != *rb.Premium.Sub ||
		ra.Margin.Main != rb.Margin.Main || len(a.Tiers) != len(b.Tiers) {
		t.Errorf("selection or yield moved with the price: %+v vs %+v", ra, rb)
	}
}

// covers: A5
func TestCandidatesShowsSpotAndQuoteTimes(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 11, 9, 20, 59, 0, 0, time.UTC)
	v, _ := tiersJSON(t, priceConfig("100", at, true))
	co := v.Companies[0]
	if co.SpotAt == nil || *co.SpotAt != "2026-11-09 20:59" {
		t.Errorf("spot_at = %v, want 2026-11-09 20:59", co.SpotAt)
	}
	// Without stored open rows the quote time is unknown: the computing time is not it (R-optdesk-396).
	if co.QuoteAt != nil {
		t.Errorf("quote_at = %q, want none", *co.QuoteAt)
	}
	if !co.SpotStale {
		t.Errorf("spot_stale = false, want true")
	}
}
