package structures_page

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/underlying"
)

type stubUnderlying struct {
	underlying.Reader
	rows []underlying.Row
}

func (s stubUnderlying) Current(context.Context) ([]underlying.Row, error) { return s.rows, nil }

type stubEarnings struct {
	store.EarningsDateReader
	byIssuer map[string][]contracts.EarningsDate
}

func (s stubEarnings) EarningsDates(_ context.Context, issuer string, _, _ contracts.Day) ([]contracts.EarningsDate, error) {
	return s.byIssuer[issuer], nil
}

func defendRig() *rig {
	put := func(strike string) []compute.StructureLeg {
		return []compute.StructureLeg{{Right: "P", Strike: strike, Expiry: "2027-03-19", Quantity: "-1", Multiplier: "100"}}
	}
	res := compute.StructureResult{Structures: []compute.Structure{
		{ID: "a", Underlying: "AAPL", Kind: "short_put", Decide: true, Legs: put("100"),
			DecideReasons: []string{"itm", "delta", "loss", "earnings"},
			Figures: compute.StructureFigures{ExpiryDistance: compute.FigureValue{Value: "-0.032000"},
				EarnedShare: compute.FigureValue{Value: "-2.300000"}},
			Greeks: compute.GreekSet{Delta: compute.FigureValue{Value: "76"}}},
		{ID: "t", Underlying: "TSM", Kind: "short_put", LongHold: true, Legs: put("380")},
		{ID: "m", Underlying: "MSFT", Kind: "short_put", LongHold: true, Decide: true, Legs: put("400"),
			DecideReasons: []string{"loss"}, Figures: compute.StructureFigures{EarnedShare: compute.FigureValue{Value: "-2.100000"}}},
	}}
	r := newRig(res)
	r.cfg.Ledgers = func() compute.OptionLedger {
		open := func(s string) compute.LedgerPosition {
			return compute.LedgerPosition{PositionID: s, Underlying: s, Status: "open"}
		}
		return stubReplay{got: &r.replay, res: compute.LedgerResult{Positions: []compute.LedgerPosition{open("AAPL"), open("TSM"), open("MSFT")}}}
	}
	r.cfg.Underlying = stubUnderlying{rows: []underlying.Row{
		{Symbol: "AAPL", Issuer: "cik:1"}, {Symbol: "TSM", Issuer: "cik:2"}, {Symbol: "MSFT", Issuer: "cik:3"}}}
	r.cfg.Earnings = stubEarnings{byIssuer: map[string][]contracts.EarningsDate{
		"cik:1": {{Status: "listed", ReportDate: exDay("2027-01-29")}}}}
	return r
}

func TestListDefendReasonsText(t *testing.T) {
	t.Parallel()
	// covers: A5
	r := defendRig()
	m := decode(t, r.build(t, "main"))
	hints := map[string]any{}
	for i := range 2 {
		for _, row := range groupRows(t, m, i) {
			hints[row["symbol"].(string)] = row["hint_text"]
		}
	}
	want := map[string]string{
		"AAPL": "价内 3.2%；delta −0.76；亏损 2.3 倍权利金；财报 01-29 早于到期",
		"TSM":  "长期持有",
		"MSFT": "亏损 2.1 倍权利金；长期持有",
	}
	for sym, w := range want {
		if hints[sym] != w {
			t.Errorf("%s hint = %v, want %q", sym, hints[sym], w)
		}
	}
	if got := r.in.Earnings["AAPL"]; got != "2027-01-29" {
		t.Errorf("rule input earnings AAPL = %q, want 2027-01-29", got)
	}
}
