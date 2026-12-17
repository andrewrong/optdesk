package option_result_page_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/optionresultapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/contracts/gen"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/bar"
	"github.com/atombender/go-jsonschema/pkg/types"
)

type reviewLedger struct{ pos []compute.LedgerPosition }

func (r reviewLedger) Replay(compute.LedgerInput, compute.LedgerParams) compute.LedgerResult {
	return compute.LedgerResult{Positions: r.pos}
}

type fakeReview struct{ in *optionresultapi.Input }

func (f fakeReview) Summarise(in optionresultapi.Input) optionresultapi.Review {
	*f.in = in
	return optionresultapi.Review{
		ByUnderlying: []optionresultapi.UnderlyingRow{{Underlying: "PDD", Currency: "USD", Count: 3, Premium: "1234.5000", Realized: "-56.0000"}},
		WinRate:      optionresultapi.WinRate{Closed: 3, Wins: 2, Rate: "0.666667", Small: true},
		Trades: []optionresultapi.Trade{{Underlying: "PDD", Right: "P", Strike: "100", Expiry: "2026-11-06", OpenedOn: "2026-10-01",
			ClosedOn: "2026-10-30", Ending: "closed", Currency: "USD", Premium: "300.0000", Realized: "100.0000"}},
		EarlyVsHold: optionresultapi.EarlyVsHold{
			Trades: []optionresultapi.EarlyTrade{{Underlying: "PDD", Right: "P", Strike: "100", Expiry: "2026-11-06", Currency: "USD",
				Realized: "100.0000", Close: "95", Intrinsic: "500.0000", Hold: "-200.0000", Diff: "300.0000"}},
			Totals: []optionresultapi.EarlyTotal{{Currency: "USD", Count: 1, Diff: "300.0000"}},
		},
	}
}

type fakeStockIDs struct{}

func (fakeStockIDs) StockIDs(_ context.Context, names []string) ([]store.InstrumentName, error) {
	var out []store.InstrumentName
	for _, n := range names {
		out = append(out, store.InstrumentName{InstrumentID: 7, Type: "stock", Name: n})
	}
	return out, nil
}

type fakeBars struct {
	bar.PriceBarReader
	asked *[]int64
}

func (f fakeBars) PriceBars(_ context.Context, id int64, _ string, from, to contracts.Day) ([]contracts.PriceBar, error) {
	*f.asked = append(*f.asked, id)
	if from != "2026-11-06" || to != "2026-11-06" {
		return nil, nil
	}
	return []contracts.PriceBar{{SessionDay: types.SerializableDate{Time: time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC)},
		Close: "95", Basis: gen.PriceBarBasis("trades")}}, nil
}

func TestResultPageReviewBlocks(t *testing.T) {
	t.Parallel()
	// covers: A5
	c, _ := testConfig(t, "result_ok.json")
	var in optionresultapi.Input
	var asked []int64
	c.Ledgers = func() compute.OptionLedger {
		return reviewLedger{pos: []compute.LedgerPosition{{Underlying: "PDD", Status: "closed", Right: "P", Strike: "100",
			Expiry: "2026-11-06", ClosedOn: "2026-10-30", Quantity: "-1"}}}
	}
	c.Review = func() optionresultapi.Reviewer { return fakeReview{in: &in} }
	c.StockIDs = fakeStockIDs{}
	c.Bars = fakeBars{asked: &asked}
	m := buildMap(t, c, "main")
	for _, k := range []string{"by_underlying", "win_rate", "trades", "early_vs_hold"} {
		if _, ok := m[k].(map[string]any); !ok {
			t.Fatalf("block %s missing: %v", k, m[k])
		}
	}
	if got := in.Closes[optionresultapi.CloseKey{Underlying: "PDD", Day: "2026-11-06"}]; got != "95" || len(asked) != 1 || asked[0] != 7 {
		t.Errorf("closes given to the rule = %v, bars asked %v", in.Closes, asked)
	}
	if in.AsOf != buildDay || len(in.Positions) != 1 {
		t.Errorf("review input = %+v", in)
	}
	b, _ := jsonText(m)
	for _, want := range []string{"$1,234.50", "−$56.00", "66.7%", "样本少", "$300.00", "多赚"} {
		if !strings.Contains(b, want) {
			t.Errorf("page text lacks %q", want)
		}
	}
	// without the rule the blocks are left out
	c.Review = nil
	m = buildMap(t, c, "main")
	for _, k := range []string{"by_underlying", "win_rate", "trades", "early_vs_hold"} {
		if _, ok := m[k]; ok {
			t.Errorf("block %s present without the rule", k)
		}
	}
}

func jsonText(m map[string]any) (string, error) {
	b, err := json.Marshal(m)
	return string(b), err
}
