package market_state_page

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/compute/pagefig"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/report_blocks"
)

var globalSymbols = []Symbol{
	{"SPY", "Stocks", GroupProxy}, {"TLT", "Bonds", GroupProxy},
	{"GLD", "Gold", GroupProxy}, {"DBC", "Commodities", GroupProxy},
	{"USO", "Oil", GroupProxy},
	{"XLK", "Technology", GroupSector}, {"SMH", "Semiconductors", GroupIndustry},
}

// globalConfig stores bars for every symbol of globalSymbols except those in missing.
func globalConfig(t *testing.T, missing ...string) Config {
	t.Helper()
	ids, bars := map[string]int64{}, map[int64][]contracts.PriceBar{}
	skip := map[string]bool{}
	for _, s := range missing {
		skip[s] = true
	}
	for k, s := range globalSymbols {
		if skip[s.Symbol] {
			continue
		}
		id := int64(k + 1)
		ids[s.Symbol] = id
		for i, d := range weekdays("2026-09-01", testDay) {
			bars[id] = append(bars[id], contracts.PriceBar{InstrumentID: int(id), Basis: "trades",
				SessionDay: sdate(d), Close: fmt.Sprintf("%.2f", 50+float64(i)*(0.3+0.11*float64(k))+float64(i%4))})
		}
	}
	c := fullConfig(t, sampleResult())
	c.Symbols, c.Global = globalSymbols, pagefig.NewGlobal
	c.Bars, c.StockIDs = &fakeBars{bars: bars}, fakeIDs{ids: ids}
	return c
}

func globalRows(m map[string]any) []any { return list(obj(m["global_assets"])["rows"]) }

func TestGlobalAssetsOneRowPerNonSectorAsset(t *testing.T) {
	t.Parallel()
	m := build(t, globalConfig(t))
	rows := globalRows(m)
	if len(rows) != 5 {
		t.Fatalf("rows = %d, want the 5 proxy assets of the manifest, no sector or industry fund", len(rows))
	}
	for i, want := range []string{"SPY", "TLT", "GLD", "DBC", "USO"} {
		r := obj(rows[i])
		if r["symbol"] != want || isGap(r["day"]) || isGap(r["five_day"]) {
			t.Errorf("row %d = %v, want %s with figures", i, r, want)
		}
	}
	if len(sectorRows(m)) != 4 {
		t.Errorf("sectors block rows = %d, the funds stay in one place", len(sectorRows(m)))
	}
	if err := compileSchema(t).Validate(mustAny(t, m)); err != nil {
		t.Errorf("schema: %v", err)
	}
}

func mustAny(t *testing.T, m map[string]any) any {
	t.Helper()
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestGlobalAssetsSameFiguresAsReport(t *testing.T) {
	t.Parallel()
	c := globalConfig(t, "USO")
	m := build(t, c)
	assets := make([]report_blocks.Asset, 0, len(c.Symbols))
	for _, s := range c.Symbols {
		assets = append(assets, report_blocks.Asset{Symbol: s.Symbol, Label: s.Label, Group: s.Group})
	}
	rc := report_blocks.Config{Zone: testZone, Assets: assets, Bars: c.Bars, StockIDs: c.StockIDs, Global: pagefig.NewGlobal}
	at := time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)
	b, err := report_blocks.GlobalAssets(rc)(context.Background(), testDay, at)
	if err != nil {
		t.Fatal(err)
	}
	rep := list(obj(decode(t, b))["proxies"])
	rows := globalRows(m)
	if len(rep) != len(rows) {
		t.Fatalf("report has %d proxies, market state %d rows", len(rep), len(rows))
	}
	cmp := func(i int, key, repKey string) {
		t.Helper()
		got, want := obj(rows[i])[key], obj(rep[i])[repKey]
		_, repGap := obj(want)["reason"] // a gap of the report block has no kind
		if isGap(got) != repGap {
			t.Errorf("row %d %s: %v against %v", i, key, got, want)
			return
		}
		if repGap {
			if obj(got)["reason"] != obj(want)["reason"] {
				t.Errorf("row %d %s reason: %v against %v", i, key, got, want)
			}
			return
		}
		if fmt.Sprint(obj(got)["value"]) != fmt.Sprint(obj(want)["value"]) {
			t.Errorf("row %d %s: value %v against %v", i, key, obj(got)["value"], obj(want)["value"])
		}
	}
	for i := range rows {
		if obj(rows[i])["symbol"] != obj(rep[i])["symbol"] {
			t.Fatalf("row %d: %v against %v", i, rows[i], rep[i])
		}
		cmp(i, "day", "day")
		cmp(i, "five_day", "five_day")
	}
}

func TestGlobalAssetWithoutBarsHasGapReason(t *testing.T) {
	t.Parallel()
	m := build(t, globalConfig(t, "GLD"))
	rows := globalRows(m)
	if len(rows) != 5 {
		t.Fatalf("rows = %d, a missing asset keeps its row", len(rows))
	}
	gld := obj(rows[2])
	for _, k := range []string{"day", "five_day"} {
		g := obj(gld[k])
		if !isGap(g) || g["reason"] != "no_data" || g["text"] == "" {
			t.Errorf("GLD %s = %v, want a no_data gap with text", k, g)
		}
	}
	if isGap(obj(rows[0])["day"]) {
		t.Errorf("SPY must keep its figure: %v", rows[0])
	}
	if err := compileSchema(t).Validate(mustAny(t, m)); err != nil {
		t.Errorf("schema: %v", err)
	}
}

func TestGlobalAssetsNoReaderIsGap(t *testing.T) {
	t.Parallel()
	c := globalConfig(t)
	c.Global = nil
	rows := globalRows(build(t, c))
	if len(rows) != 5 || obj(obj(rows[0])["day"])["reason"] != "no_reader" {
		t.Errorf("rows = %v", rows)
	}
}

func TestNoProxyAssetsOmitsTheBlock(t *testing.T) {
	t.Parallel()
	m := build(t, fullConfig(t, sampleResult()))
	if _, ok := m["global_assets"]; ok {
		t.Errorf("global_assets present without proxy symbols")
	}
}
