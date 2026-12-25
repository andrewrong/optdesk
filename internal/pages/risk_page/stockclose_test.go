package risk_page_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/risk_page"
	"github.com/andrewrong/optdesk/internal/store"
)

// barsByID answers the bars of the instrument ids it holds.
type barsByID map[int64][]contracts.PriceBar

func (b barsByID) PriceBars(_ context.Context, id int64, _ string, _, _ contracts.Day) ([]contracts.PriceBar, error) {
	return b[id], nil
}

func barOn(d, price string) contracts.PriceBar {
	at, _ := time.Parse(time.DateOnly, d)
	return contracts.PriceBar{SessionDay: types.SerializableDate{Time: at}, Close: price}
}

// barConfig holds the given stocks and no option; the k-th stock has the instrument id 3000+k and the bars of its
// symbol.
func barConfig(bars map[string]contracts.PriceBar, stocks ...store.Position) risk_page.Config {
	c := okConfig(compute.StructureResult{}, stocks...)
	var ids stockIDsOf
	byID := barsByID{}
	for k, s := range stocks {
		id := int64(3000 + k)
		ids = append(ids, store.InstrumentName{InstrumentID: id, Type: "stock", Name: s.Symbol})
		if b, ok := bars[s.Symbol]; ok {
			byID[id] = []contracts.PriceBar{b}
		}
	}
	c.StockIDs, c.Bars = ids, byID
	return c
}

func deltaTotal(t *testing.T, m map[string]any) float64 {
	t.Helper()
	tot, ok := block(m, "delta")["total"].(map[string]any)
	if !ok {
		t.Fatalf("no delta total: %v", block(m, "delta"))
	}
	v, _ := tot["value"].(float64)
	return v
}

// covers: A1
func TestRiskDeltaUsesBarCloseWithoutOptions(t *testing.T) {
	t.Parallel()
	c := barConfig(map[string]contracts.PriceBar{"AAA": barOn("2026-11-10", "25"), "BBB": barOn("2026-11-09", "4.5")},
		stk("AAA", 1, "100", "USD"), stk("BBB", 2, "10", "USD"))
	m, _ := build(t, c, "main")
	// 100 x 25 + 10 x 4.5; BBB's close is of the day before.
	if got := deltaTotal(t, m); got != 2545 {
		t.Fatalf("total = %v", got)
	}
}

// covers: A2
func TestRiskDeltaConvertsJPYStock(t *testing.T) {
	t.Parallel()
	c := barConfig(map[string]contracts.PriceBar{"AAA": barOn("2026-11-10", "25"), "7011": barOn("2026-11-10", "3000")},
		stk("AAA", 1, "100", "USD"), stk("7011", 2, "100", "JPY"))
	c.Fx = fxOf{rate: "150"}
	m, _ := build(t, c, "main")
	// 2,500 dollars and 100 x 3000 yen / 150 = 2,000 dollars.
	if got := deltaTotal(t, m); got != 4500 {
		t.Fatalf("total = %v", got)
	}
	c.Fx = nil
	m, _ = build(t, c, "main")
	if got := deltaTotal(t, m); got != 2500 {
		t.Fatalf("total without a rate = %v", got)
	}
	d := block(m, "delta")
	if text := d["total"].(map[string]any)["text"].(string); strings.Contains(text, "¥") {
		t.Errorf("yen in the total without a rate: %q", text)
	}
	if mean := d["meaning"].(string); !strings.Contains(mean, "缺汇率") || !strings.Contains(mean, "7011") {
		t.Errorf("meaning = %q", mean)
	}
}

// covers: A3
func TestRiskDeltaStaleBarExcluded(t *testing.T) {
	t.Parallel()
	// The page day 2026-11-10 is a Tuesday: 11-05 is three session days before it, 11-04 four.
	c := barConfig(map[string]contracts.PriceBar{"AAA": barOn("2026-11-05", "25"), "BBB": barOn("2026-11-04", "4.5")},
		stk("AAA", 1, "100", "USD"), stk("BBB", 2, "10", "USD"))
	m, _ := build(t, c, "main")
	if got := deltaTotal(t, m); got != 2500 {
		t.Fatalf("total = %v", got)
	}
	d := block(m, "delta")
	if rows := d["rows"].([]any); len(rows) != 1 {
		t.Fatalf("rows = %v", rows)
	}
	if mean := d["meaning"].(string); !strings.Contains(mean, "缺现价") || !strings.Contains(mean, "BBB") ||
		!strings.Contains(mean, "2026-11-04") {
		t.Errorf("meaning = %q", mean)
	}
}

// covers: A5
func TestRiskDeltaCoverageText(t *testing.T) {
	t.Parallel()
	c := barConfig(map[string]contracts.PriceBar{
		"AAA": barOn("2026-11-10", "25"), "BBB": barOn("2026-11-04", "4.5"), "7011": barOn("2026-11-10", "3000"),
	}, stk("AAA", 1, "100", "USD"), stk("BBB", 2, "10", "USD"), stk("CCC", 3, "10", "USD"), stk("7011", 4, "100", "JPY"))
	m, _ := build(t, c, "main")
	d := block(m, "delta")
	if text := d["total"].(map[string]any)["text"]; text != "$2,500.00；计入 1 只，缺 3 只" {
		t.Errorf("total text = %v", text)
	}
	const want = "；计入 1 只：AAA；缺 3 只：7011（缺汇率）、BBB（缺现价，最新收盘 2026-11-04）、CCC（缺现价）"
	if mean := d["meaning"].(string); !strings.HasSuffix(mean, want) {
		t.Errorf("meaning = %q", mean)
	}
}

// A book too long for the block's text keeps every code, in the notes.
func TestRiskDeltaCoverageTextOfManyStocks(t *testing.T) {
	t.Parallel()
	bars := map[string]contracts.PriceBar{}
	var stocks []store.Position
	for i := range 45 {
		sym := fmt.Sprintf("SYM%02d", i)
		bars[sym] = barOn("2026-11-10", "1")
		stocks = append(stocks, stk(sym, int64(i+1), "1", "USD"))
	}
	m, _ := build(t, barConfig(bars, stocks...), "main")
	if mean := block(m, "delta")["meaning"].(string); !strings.Contains(mean, "计入 45 只，缺 0 只") {
		t.Errorf("meaning = %q", mean)
	}
	var notes strings.Builder
	for _, n := range m["notes"].([]any) {
		notes.WriteString(n.(string))
	}
	for _, s := range stocks {
		if !strings.Contains(notes.String(), s.Symbol) {
			t.Errorf("notes lack %s: %q", s.Symbol, notes.String())
		}
	}
}
