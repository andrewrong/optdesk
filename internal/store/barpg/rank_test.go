package barpg

import (
	"context"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"

	"github.com/andrewrong/optdesk/internal/store/shared"
)

// covers: A1
func TestSourceRankConfigFile(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../shared/source_rank.toml")
	if err != nil {
		t.Fatalf("source rank config: %v", err)
	}
	var cfg struct {
		Rank map[string][]string `toml:"rank"`
	}
	if err := toml.Unmarshal(raw, &cfg); err != nil {
		t.Fatalf("parse: %v", err)
	}
	want := map[string][]string{
		"price_bar": {"ibkr", "yfinance"},
		"fx_rate":   {"ibkr_midpoint", "fred_h10"},
	}
	for ds, order := range want {
		if !reflect.DeepEqual(cfg.Rank[ds], order) {
			t.Errorf("rank[%s] = %v, want %v", ds, cfg.Rank[ds], order)
		}
	}
}

// covers: A2
func TestPriceBarUpsertTakesSourceOrderFromConfig(t *testing.T) {
	t.Parallel()
	f := &fakeDB{}
	if _, err := (&Store{db: f}).UpsertPriceBars(context.Background(), bars(1), "run"); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 1 {
		t.Fatalf("calls = %d", len(f.calls))
	}
	c := f.calls[0]
	if strings.Contains(c.sql, "'ibkr'") || strings.Contains(c.sql, "'yfinance'") {
		t.Errorf("statement spells a source: %s", c.sql)
	}
	last := c.args[len(c.args)-1]
	if !reflect.DeepEqual(last, []string{"ibkr", "yfinance"}) {
		t.Errorf("last argument = %#v, want the price_bar source order", last)
	}
}

func TestSwappedConfigSwapsWhatTheStoreAsksFor(t *testing.T) {
	t.Parallel()
	ranks, err := shared.ParseSourceRanks([]byte("[rank]\nprice_bar = [\"yfinance\", \"ibkr\"]\nfx_rate = [\"fred_h10\", \"ibkr_midpoint\"]\n"))
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeDB{}
	s := (&Store{db: f}).WithSourceRanks(ranks)
	if _, err := s.UpsertPriceBars(context.Background(), bars(1), "run"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpsertFxRates(context.Background(), fxRows(1), "run"); err != nil {
		t.Fatal(err)
	}
	for i, want := range [][]string{{"yfinance", "ibkr"}, {"fred_h10", "ibkr_midpoint"}} {
		a := f.calls[i].args
		if got := a[len(a)-1]; !reflect.DeepEqual(got, want) {
			t.Errorf("call %d order = %v, want %v", i, got, want)
		}
	}
}
