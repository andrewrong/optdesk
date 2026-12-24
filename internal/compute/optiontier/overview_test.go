package optiontier

import (
	"reflect"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/optiontierapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// overCap is a fit row the candidates job dropped only for the per-company cap.
var overCap = stored("over_cap:3")

func TestBlockInRangeAndOutRange(t *testing.T) {
	t.Parallel()
	// covers: A1
	p := DefaultParams()
	p.PerCompany = 1
	b := blocksOf(t, p,
		mk("low", "A", bid("0.5")),
		mk("cap", "A", func(r *optiontierapi.Row) { r.Bid = "3"; overCap(r) }),
		mk("high", "A", bid("2")),
		mk("check", "A", func(r *optiontierapi.Row) { r.Delta = "-0.5" }),     // check: delta above the bound
		mk("itm", "A", func(r *optiontierapi.Row) { r.Bid = "7"; rowITM(r) }), // grey, time value 2: a high yield
		mk("out", "A", func(r *optiontierapi.Row) { r.Bid = "0.2"; rowOutBand(r) }),
		mk("oi", "A", func(r *optiontierapi.Row) {
			r.DTE = 0
			r.Marks = []string{markNotInStrategy, "delta_out:0.45:0.15-0.3"}
		}),
	)[0]
	if want := []string{"cap", "high", "check", "low"}; !reflect.DeepEqual(b.InRange, want) {
		t.Errorf("InRange = %v, want %v", b.InRange, want)
	}
	// yields: itm about 23, out about 2.5, the row without yield last
	if want := []string{"itm", "out", "oi"}; !reflect.DeepEqual(b.OutRange, want) {
		t.Errorf("OutRange = %v, want %v", b.OutRange, want)
	}
}

func TestBlockMarginAndBelowSpotOrders(t *testing.T) {
	t.Parallel()
	// covers: A2
	// break-even is strike - bid: margin is against the buy price 95, the distance below spot against 100.
	row := func(key, strike, bid, buy string, dte int, more ...func(*optiontierapi.Row)) optiontierapi.Row {
		return mk(key, "A", func(r *optiontierapi.Row) {
			r.Strike, r.Bid, r.BuyPrice, r.DTE = strike, bid, buy, dte
			for _, m := range more {
				m(r)
			}
		})
	}
	out := stored("otm_low:1:5-15")
	b := blockOf(t,
		row("near", "92", "1", "95", 30),         // break-even 91
		row("far", "85", "1", "95", 30),          // 84
		row("nobuy", "80", "1", "", 30),          // 79: no margin, farthest below spot
		row("tieK", "90", "1", "95", 30),         // 89
		row("tieLate", "90", "1", "95", 40),      // 89
		row("tieHigh", "91", "2", "95", 30),      // 89
		row("tieA", "90", "1", "95", 30),         // 89
		row("outNear", "90", "1", "95", 30, out), // 89
		row("outFar", "70", "1", "95", 30, out),  // 69: the largest margin of all, still after the in-range rows
		row("outNoBid", "70", "", "95", 30),      // no break-even
	)
	cases := []struct {
		name      string
		got, want []string
	}{
		{"ByMargin", b.ByMargin, []string{"far", "tieA", "tieK", "tieHigh", "tieLate", "near", "nobuy", "outFar", "outNear", "outNoBid"}},
		{"ByBelowSpot", b.ByBelowSpot, []string{"nobuy", "far", "tieA", "tieK", "tieHigh", "tieLate", "near", "outFar", "outNear", "outNoBid"}},
	}
	for _, c := range cases {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("%s = %v, want %v", c.name, c.got, c.want)
		}
	}
}

func TestBlockBestAndSpotVsBuy(t *testing.T) {
	t.Parallel()
	// covers: A3
	cases := []struct {
		name, spot, buy, best, vs string
		mod                       func(*optiontierapi.Row)
	}{
		{"spot above buy", "100", "80", "13.5185", "25.0000", nil},
		{"spot below buy", "100", "125", "13.5185", "-20.0000", nil},
		{"no spot", "", "95", "", "", nil},
		{"no buy price", "100", "", "13.5185", "", nil},
		{"nothing in range", "100", "80", "", "25.0000", stored("otm_low:1:5-15")},
	}
	for _, c := range cases {
		b := blockOf(t, mk("k", "A", func(r *optiontierapi.Row) {
			r.Spot, r.BuyPrice = c.spot, c.buy
			if c.mod != nil {
				c.mod(r)
			}
		}))
		if b.BestInRange != c.best || b.SpotVsBuyPct != c.vs {
			t.Errorf("%s: BestInRange %q SpotVsBuyPct %q, want %q %q", c.name, b.BestInRange, b.SpotVsBuyPct, c.best, c.vs)
		}
	}
}

func TestVerdictUnderBuyAndEarningsFlag(t *testing.T) {
	t.Parallel()
	// covers: A4
	// strike 90, bid 1: break-even 89; expiry 2026-12-17.
	cases := []struct {
		name, buy, strike, earnings string
		underBuy, before            bool
	}{
		{"under buy, earnings before", "95", "90", "2026-12-01", true, true},
		{"equal to buy, earnings on expiry", "89", "90", "2026-12-17", false, true},
		{"above buy, earnings after", "80", "90", "2026-12-18", false, false},
		{"no buy price, earnings unknown", "", "90", "", false, false},
		{"grey row keeps both flags", "120", "105", "2026-12-01", true, true},
	}
	for _, c := range cases {
		r := mk("k", "A", func(r *optiontierapi.Row) {
			r.BuyPrice, r.Strike, r.NextEarnings = c.buy, c.strike, contracts.Day(c.earnings)
		})
		res, err := New(&fakeEvaluator{}).Judge(optiontierapi.Input{Day: "2026-11-17", Rows: []optiontierapi.Row{r}})
		if err != nil {
			t.Fatalf("Judge: %v", err)
		}
		if v := res.Verdicts[0]; v.UnderBuy != c.underBuy || v.EarningsBeforeExpiry != c.before {
			t.Errorf("%s: UnderBuy %v EarningsBeforeExpiry %v, want %v %v", c.name, v.UnderBuy, v.EarningsBeforeExpiry, c.underBuy, c.before)
		}
	}
}
