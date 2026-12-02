package pagefig_test

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/blockapi"
	"github.com/andrewrong/optdesk/internal/compute/pagefig"
)

// factors is what the shared definition hands over: the USD multiplier by currency.
var factors = map[string]string{"USD": "1", "JPY": "0.01"}

func tiles(ss ...compute.Structure) blockapi.OptionTilesOut {
	lone := map[string]bool{}
	for _, s := range ss {
		lone[s.ID] = s.Kind == "long_call" || s.Kind == "long_put"
	}
	return pagefig.NewOptionTiles().Tiles(blockapi.OptionTilesIn{Structures: ss, Factor: factors, LoneBuys: lone})
}

func leg(qty, price string) compute.StructureLeg {
	return compute.StructureLeg{Quantity: qty, OpenPrice: price, Multiplier: "100"}
}

func st(kind, ccy, maxLoss string, legs ...compute.StructureLeg) compute.Structure {
	s := compute.Structure{ID: kind, Kind: kind, Currency: ccy, Legs: legs}
	if maxLoss == "" {
		s.Figures.MaxLoss = compute.FigureValue{Gap: "no_rule"}
	} else {
		s.Figures.MaxLoss = compute.FigureValue{Value: maxLoss}
	}
	return s
}

func TestMaxLossSumsAndLeavesLoneBuyOut(t *testing.T) {
	t.Parallel()
	o := tiles(
		st("short_put", "USD", "-4500.50", leg("-1", "1")),
		st("put_spread", "USD", "-300", leg("-1", "2"), leg("1", "1")),
		st("call_debit_spread", "USD", "-200", leg("-1", "1"), leg("1", "3")),
		st("long_call", "USD", "-100", leg("1", "1")),
	)
	if o.MaxLossUsd != (blockapi.UsdText{Value: "5000.50", Dollars: "5001"}) || o.MaxLossGap != "" || o.OpenCount != 3 {
		t.Fatalf("%+v", o)
	}
}

func TestMaxLossConvertsByFactor(t *testing.T) {
	t.Parallel()
	o := tiles(st("short_put", "JPY", "-99999", leg("-1", "100")), st("short_put", "USD", "-50", leg("-1", "1")))
	if o.OtherCurrency != 0 || o.MaxLossUsd.Value != "1049.99" {
		t.Fatalf("%+v", o)
	}
}

func TestMaxLossUncoveredCallGap(t *testing.T) {
	t.Parallel()
	o := tiles(st("naked_call", "USD", "", leg("-1", "1")), st("short_put", "USD", "-200", leg("-1", "1")))
	if o.MaxLossGap != "no_data" || o.Uncovered != 1 || o.Unnumbered != 0 || o.MaxLossUsd.Value != "200.00" {
		t.Fatalf("%+v", o)
	}
	o = tiles(st("naked_call", "USD", "", leg("-1", "1")))
	if o.MaxLossGap != "no_data" || o.MaxLossUsd != (blockapi.UsdText{}) {
		t.Fatalf("alone %+v", o)
	}
}

func TestCoveredCallNotCountedInMaxLoss(t *testing.T) {
	t.Parallel()
	o := tiles(st("covered_call", "USD", "", leg("-1", "1")), st("short_put", "USD", "-50", leg("-1", "1")))
	if o.Covered != 1 || o.Uncovered != 0 || o.Unnumbered != 0 || o.MaxLossGap != "" || o.MaxLossUsd.Value != "50.00" {
		t.Fatalf("%+v", o)
	}
}

func TestMaxLossUnnumbered(t *testing.T) {
	t.Parallel()
	o := tiles(
		st("covered_call", "USD", "", leg("-1", "1")),
		st("other", "USD", "", leg("1", "2"), leg("-1", "1")),
		st("short_put", "USD", "-50", leg("-1", "1")),
	)
	if o.Unnumbered != 1 || o.Covered != 1 || o.MaxLossGap != "" || o.MaxLossUsd.Value != "50.00" {
		t.Fatalf("%+v", o)
	}
}

func TestCurrencyWithoutFactorIsAGapNotOne(t *testing.T) {
	t.Parallel()
	o := tiles(st("short_put", "CNH", "-99999", leg("-1", "100")), st("short_put", "USD", "-50", leg("-1", "1")))
	if o.OtherCurrency != 1 || o.OpenCount != 2 || o.MaxLossUsd.Value != "50.00" {
		t.Fatalf("%+v", o)
	}
	o = tiles(st("short_put", "CNH", "", leg("-1", "100")), st("short_put", "", "", leg("-1", "100")))
	if o.MaxLossGap != "unsupported_currency" || o.OtherCurrency != 2 || o.OpenCount != 2 {
		t.Fatalf("%+v", o)
	}
}

func TestUnreadableLegNotSummed(t *testing.T) {
	t.Parallel()
	o := tiles(st("short_put", "USD", "-70", leg("-1", "bad")), st("short_put", "USD", "-50", leg("-1", "1")))
	if o.Unreadable != 1 || o.MaxLossUsd.Value != "50.00" {
		t.Fatalf("%+v", o)
	}
}

func TestHalfCentRounding(t *testing.T) {
	t.Parallel()
	// Two parts of 0.004: each rounds to 0.00, the exact sum 0.008 rounds to 0.01.
	o := tiles(st("short_put", "USD", "-0.004", leg("-1", "1")), st("short_put", "USD", "-0.004", leg("-1", "1")))
	if o.MaxLossUsd != (blockapi.UsdText{Value: "0.01", Dollars: "0"}) {
		t.Fatalf("%+v", o)
	}
	o = tiles(st("short_put", "USD", "-0.5", leg("-1", "1")))
	if o.MaxLossUsd != (blockapi.UsdText{Value: "0.50", Dollars: "1"}) {
		t.Fatalf("%+v", o.MaxLossUsd)
	}
	o = tiles(st("short_put", "USD", "-0.005", leg("-1", "1")))
	if o.MaxLossUsd.Value != "0.01" {
		t.Fatalf("%+v", o.MaxLossUsd)
	}
}

func TestEmptyInputZero(t *testing.T) {
	t.Parallel()
	o := tiles()
	if o.MaxLossUsd != (blockapi.UsdText{Value: "0.00", Dollars: "0"}) || o.MaxLossGap != "" || o.OpenCount != 0 {
		t.Fatalf("%+v", o)
	}
}
