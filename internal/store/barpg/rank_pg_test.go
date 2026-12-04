//go:build pg

package barpg

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/bar"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
	"github.com/andrewrong/optdesk/internal/store/shared"
)

func sourceOf(ctx context.Context, t *testing.T, name string) string {
	t.Helper()
	var src string
	if err := pgtest.ConnAs(t, name).QueryRow(ctx, `SELECT source FROM obs.price_bar`).Scan(&src); err != nil {
		t.Fatal(err)
	}
	return src
}

// covers: A2
func TestHigherRankedSourceWins(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	name := newDatabase(t)
	st := openWriter(ctx, t, name)
	put := func(source, closeText string) bar.BarWriteCount {
		t.Helper()
		b := pbar(7, "trades", 1, "2026-11-05", closeText)
		setText(&b.Source, source)
		c, err := st.UpsertPriceBars(ctx, []contracts.PriceBar{b}, "run")
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	put("yfinance", "10")
	if c := put("ibkr", "11"); c.Written != 1 || sourceOf(ctx, t, name) != "ibkr" {
		t.Errorf("higher over lower: %+v", c)
	}
	if c := put("yfinance", "12"); c.Unchanged != 1 || sourceOf(ctx, t, name) != "ibkr" {
		t.Errorf("lower over higher: %+v", c)
	}
}

// covers: A1
func TestSourceRankFromConfig(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	name := newDatabase(t)
	ranks, err := shared.ParseSourceRanks([]byte("[rank]\nprice_bar = [\"yfinance\", \"ibkr\"]\n"))
	if err != nil {
		t.Fatal(err)
	}
	st := openWriter(ctx, t, name).WithSourceRanks(ranks)
	put := func(source, closeText string) {
		t.Helper()
		b := pbar(7, "trades", 1, "2026-11-05", closeText)
		setText(&b.Source, source)
		if _, err := st.UpsertPriceBars(ctx, []contracts.PriceBar{b}, "run"); err != nil {
			t.Fatal(err)
		}
	}
	put("ibkr", "10")
	put("yfinance", "11")
	if got := sourceOf(ctx, t, name); got != "yfinance" {
		t.Errorf("source = %q, want yfinance after the order was swapped", got)
	}
}
