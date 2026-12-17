package option_boards

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

func liveOpen(id int, iv, theta, gamma, vega float64) contracts.OptionOpen {
	return contracts.OptionOpen{
		InstrumentID: id, Slot: "0945", Status: 1, MarketDataType: 1, Bid: new(1.5), Ask: new(1.6), Delta: new(-0.2),
		IvDecimal: &iv, ThetaPerCalendarDay: &theta, Gamma: &gamma, VegaPerVolPoint: &vega, Volume: new(77.0),
		EventTs: new(time.Date(2026, 11, 10, 14, 45, 0, 0, time.UTC)),
	}
}

func TestStockContractsIVPercent(t *testing.T) {
	t.Parallel()
	// covers: A1
	p, _ := buildStockPayload(t, stockCfg(stockDay, stockFixture(), "AAPL"), stockDay)
	if got := p.Contracts.Rows[1].Cells[5]; got != "38.0%" {
		t.Errorf("archived iv = %q, want 38.0%%", got)
	}
	opens := []contracts.OptionOpen{liveOpen(101, 0.332058379876575, -0.03, 0.04, 0.06)}
	lp, _ := stockWithQuotes(t, &fakeOpens{rows: opens})
	found := false
	for _, l := range lp.Contracts.Rows {
		if l.Quote.Source == "open_pull" {
			found = true
			if l.Cells[5] != "33.2%" {
				t.Errorf("live iv = %q, want 33.2%%", l.Cells[5])
			}
		}
	}
	if !found {
		t.Fatal("no live row")
	}
}

func TestStockVolPercent(t *testing.T) {
	t.Parallel()
	// covers: A2
	f := figuresOf("AAPL", "2026-11-10", "0.030000")
	f.rows[volKey{"market.iv_ibkr", "AAPL"}] = []contracts.ReadingRecord{volRec("2026-11-10", "0.768326000000")}
	v := volOf(t, f, stockFixture(), "AAPL")
	if got := v.Rows[0].Text; got != "76.8%" {
		t.Errorf("iv_name = %q, want 76.8%%", got)
	}
}

// No-Red: Θ, Γ and Vega already print at four fixed decimals on both paths; this protects it.
func TestStockGreeksFixedDecimals(t *testing.T) {
	t.Parallel()
	// covers: A3
	p, _ := buildStockPayload(t, stockCfg(stockDay, stockFixture(), "AAPL"), stockDay)
	c := p.Contracts.Rows[1].Cells
	if c[6] != "−0.0200" || c[7] != "0.0310" || c[8] != "0.0500" {
		t.Errorf("archived greeks = %v", c[6:9])
	}
	lp, _ := stockWithQuotes(t, &fakeOpens{rows: []contracts.OptionOpen{liveOpen(101, 0.3, -0.02, 0.031, 0.05)}})
	for _, l := range lp.Contracts.Rows {
		if l.Quote.Source == "open_pull" && (l.Cells[6] != "−0.0200" || l.Cells[7] != "0.0310" || l.Cells[8] != "0.0500") {
			t.Errorf("live greeks = %v", l.Cells[6:9])
		}
	}
}

func TestStockVolAllRowsPercent(t *testing.T) {
	t.Parallel()
	// covers: A1
	f := figuresOf("AAPL", "2026-11-10", "0.030000")
	set := func(id, val string) {
		f.rows[volKey{id, "AAPL"}] = []contracts.ReadingRecord{volRec("2026-11-10", val)}
	}
	set("market.rv20", "0.468253000000")
	set("market.rv60", "0.368376000000")
	set("market.vol_forecast_err", "-0.012000")
	v := volOf(t, f, stockFixture(), "AAPL")
	want := map[string]string{"rv20": "46.8%", "rv60": "36.8%", "edge": "+3.0%", "forecast_err": "-1.2%"}
	for _, r := range v.Rows {
		if w, ok := want[r.Label]; ok && r.Text != w {
			t.Errorf("%s = %q, want %q", r.Label, r.Text, w)
		}
		if !strings.HasSuffix(r.Text, "%") {
			t.Errorf("%s = %q, not a percent", r.Label, r.Text)
		}
	}
	if v.Coaching != volAbove {
		t.Errorf("coaching = %q, want above", v.Coaching)
	}
}

func TestStockContractsYieldOneDecimal(t *testing.T) {
	t.Parallel()
	// covers: A2
	p, _ := buildStockPayload(t, stockCfg(stockDay, stockFixture(), "AAPL"), stockDay)
	for i, r := range p.Contracts.Rows {
		y := r.Cells[10]
		if y == gapText {
			continue
		}
		if !regexp.MustCompile(`^-?\d+\.\d%$`).MatchString(y) {
			t.Errorf("row %d yield = %q, want one decimal percent", i, y)
		}
	}
}
