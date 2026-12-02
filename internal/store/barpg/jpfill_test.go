package barpg

import (
	"context"
	"strings"
	"testing"
)

// A JPY day filled from IB is an ibkr trades row: the upsert statement lets it replace a yfinance row and
// never lets a yfinance row replace it.
func TestJpFillFromIbkrSourceRule(t *testing.T) {
	t.Parallel()
	f := &fakeDB{}
	rows := bars(1)
	rows[0].Currency = "JPY"
	if _, err := (&Store{db: f}).UpsertPriceBars(context.Background(), rows, "bars_refresh:2026-11-09"); err != nil {
		t.Fatal(err)
	}
	c := f.calls[0]
	if !strings.Contains(c.sql, "EXCLUDED.source = 'ibkr' OR obs.price_bar.source <> 'ibkr'") {
		t.Errorf("source rule missing: %s", c.sql)
	}
	if !contains(c.args, "ibkr") || !contains(c.args, "JPY") {
		t.Errorf("args %v", c.args)
	}
}

// The write is keyed by basis: an ibkr trades row cannot overwrite the adjusted_last row of the same day, so
// the two adjustment bases are never mixed in one row.
func TestNoMixedAdjustmentKeyedByBasis(t *testing.T) {
	t.Parallel()
	if !strings.Contains(upsertPriceBarSQL, "ON CONFLICT (instrument_id, basis, session_day)") {
		t.Errorf("conflict key lacks basis: %s", upsertPriceBarSQL)
	}
	f := &fakeDB{}
	if _, err := (&Store{db: f}).UpsertPriceBars(context.Background(), bars(1), "bars_refresh:2026-11-09"); err != nil {
		t.Fatal(err)
	}
	if f.calls[0].args[2] != "trades" {
		t.Errorf("basis arg %v", f.calls[0].args[2])
	}
}

func contains(args []any, want string) bool {
	for _, a := range args {
		if s, ok := a.(string); ok && s == want {
			return true
		}
	}
	return false
}
