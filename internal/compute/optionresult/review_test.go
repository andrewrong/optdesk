package optionresult

import (
	"fmt"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/optionresultapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// rpos is a closed position of an underlying: qty signed, price the opening price per share (multiplier 100).
func rpos(id, under, right, strike, expiry, status, qty, price, realized, openedOn, closedOn string) compute.LedgerPosition {
	p := pos(id, status, "USD", qty, price, realized, closedOn)
	p.Underlying, p.Right, p.Strike, p.Expiry, p.OpenedOn = under, right, strike, expiry, contracts.Day(openedOn)
	return p
}

func review(closes map[optionresultapi.CloseKey]string, asOf string, ps ...compute.LedgerPosition) optionresultapi.Review {
	return NewReview().Summarise(optionresultapi.Input{Positions: ps, Closes: closes, AsOf: contracts.Day(asOf)})
}

func TestSummariseByUnderlying(t *testing.T) {
	t.Parallel()
	// covers: A1
	got := review(nil, "2026-12-01",
		rpos("1", "PDD", "P", "100", "2026-11-20", "expired", "-1", "2", "200", "2026-10-20", "2026-11-20"),
		rpos("2", "PDD", "C", "120", "2026-11-20", "closed", "-2", "1", "-50", "2026-10-25", "2026-11-10"),
		rpos("3", "CPSH", "P", "5", "2026-11-20", "assigned", "-1", "0.5", "50", "2026-10-25", "2026-11-20"),
		rpos("4", "ZZZ", "P", "5", "2026-12-20", "open", "-1", "0.5", "", "2026-11-25", ""),
	)
	want := []optionresultapi.UnderlyingRow{
		{Underlying: "CPSH", Currency: "USD", Count: 1, Premium: "50.0000", Realized: "50.0000"},
		{Underlying: "PDD", Currency: "USD", Count: 2, Premium: "400.0000", Realized: "150.0000"},
	}
	if fmt.Sprint(got.ByUnderlying) != fmt.Sprint(want) {
		t.Fatalf("by underlying = %+v, want %+v", got.ByUnderlying, want)
	}
}

func TestSummariseWinRate(t *testing.T) {
	t.Parallel()
	// covers: A2
	var ps []compute.LedgerPosition
	for i := range 4 {
		r := "100"
		if i == 3 {
			r = "-10"
		}
		ps = append(ps, rpos(fmt.Sprint(i), "PDD", "P", "100", "2026-11-20", "closed", "-1", "1", r, "2026-10-01", "2026-11-01"))
	}
	w := review(nil, "2026-12-01", ps...).WinRate
	if w.Closed != 4 || w.Wins != 3 || w.Rate != "0.750000" || !w.Small {
		t.Fatalf("win rate = %+v", w)
	}
	for i := 4; i < 20; i++ {
		ps = append(ps, rpos(fmt.Sprint(i), "PDD", "P", "100", "2026-11-20", "closed", "-1", "1", "0", "2026-10-01", "2026-11-01"))
	}
	w = review(nil, "2026-12-01", ps...).WinRate
	if w.Closed != 20 || w.Wins != 3 || w.Rate != "0.150000" || w.Small {
		t.Fatalf("win rate of 20 = %+v", w)
	}
	if w := review(nil, "2026-12-01").WinRate; w.Rate != "" || w.Closed != 0 {
		t.Fatalf("empty win rate = %+v", w)
	}
}

func TestSummariseTradesLast180Days(t *testing.T) {
	t.Parallel()
	got := review(nil, "2026-12-01",
		rpos("old", "OLD", "P", "10", "2026-05-01", "expired", "-1", "1", "100", "2026-04-01", "2026-05-01"),
		rpos("a", "PDD", "C", "120", "2026-11-20", "closed", "-2", "1", "-50", "2026-10-25", "2026-11-10"),
	).Trades
	want := optionresultapi.Trade{Underlying: "PDD", Right: "C", Strike: "120", Expiry: "2026-11-20", OpenedOn: "2026-10-25",
		ClosedOn: "2026-11-10", Ending: "closed", Currency: "USD", Premium: "200.0000", Realized: "-50.0000"}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("trades = %+v", got)
	}
}

func TestEarlyVsHoldIntrinsic(t *testing.T) {
	t.Parallel()
	// covers: A3
	closes := map[optionresultapi.CloseKey]string{
		{Underlying: "PDD", Day: "2026-11-20"}: "95",  // put 100: intrinsic 5
		{Underlying: "AAA", Day: "2026-11-20"}: "110", // call 100: intrinsic 10
	}
	got := review(closes, "2026-12-01",
		// premium 300, held to expiry 300-500=-200, closed early for +100: closing early earned 300 more
		rpos("1", "PDD", "P", "100", "2026-11-20", "closed", "-1", "3", "100", "2026-10-20", "2026-11-05"),
		// two calls, premium 400, intrinsic 2*10*100=2000, hold -1600, actual -300: diff 1300
		rpos("2", "AAA", "C", "100", "2026-11-20", "closed", "-2", "2", "-300", "2026-10-20", "2026-11-05"),
		// expiry still ahead, expired normally and bought positions are not compared
		rpos("3", "PDD", "P", "100", "2026-12-18", "closed", "-1", "3", "100", "2026-10-20", "2026-11-05"),
		rpos("4", "PDD", "P", "100", "2026-11-20", "expired", "-1", "3", "300", "2026-10-20", "2026-11-20"),
		rpos("5", "PDD", "P", "100", "2026-11-20", "closed", "1", "3", "100", "2026-10-20", "2026-11-05"),
	).EarlyVsHold
	if len(got.Trades) != 2 || got.Gaps != 0 {
		t.Fatalf("early vs hold = %+v", got)
	}
	a, p := got.Trades[0], got.Trades[1] // ordered by underlying
	if a.Underlying != "AAA" || a.Intrinsic != "2000.0000" || a.Hold != "-1600.0000" || a.Diff != "1300.0000" || a.Close != "110" {
		t.Errorf("AAA = %+v", a)
	}
	if p.Intrinsic != "500.0000" || p.Hold != "-200.0000" || p.Diff != "300.0000" || p.Realized != "100.0000" {
		t.Errorf("PDD = %+v", p)
	}
	if len(got.Totals) != 1 || got.Totals[0] != (optionresultapi.EarlyTotal{Currency: "USD", Count: 2, Diff: "1600.0000"}) {
		t.Errorf("totals = %+v", got.Totals)
	}
}

func TestEarlyVsHoldOutOfTheMoney(t *testing.T) {
	t.Parallel()
	closes := map[optionresultapi.CloseKey]string{{Underlying: "PDD", Day: "2026-11-20"}: "130"}
	got := review(closes, "2026-12-01",
		rpos("1", "PDD", "P", "100", "2026-11-20", "closed", "-1", "3", "250", "2026-10-20", "2026-11-05"),
	).EarlyVsHold
	if len(got.Trades) != 1 || got.Trades[0].Intrinsic != "0.0000" || got.Trades[0].Hold != "300.0000" || got.Trades[0].Diff != "-50.0000" {
		t.Fatalf("early vs hold = %+v", got)
	}
}

func TestEarlyVsHoldMissingClose(t *testing.T) {
	t.Parallel()
	// covers: A4
	closes := map[optionresultapi.CloseKey]string{{Underlying: "PDD", Day: "2026-11-20"}: "95"}
	got := review(closes, "2026-12-01",
		rpos("1", "PDD", "P", "100", "2026-11-20", "closed", "-1", "3", "100", "2026-10-20", "2026-11-05"),
		rpos("2", "NOC", "P", "100", "2026-11-20", "closed", "-1", "3", "100", "2026-10-20", "2026-11-05"),
	).EarlyVsHold
	if len(got.Trades) != 2 || got.Gaps != 1 {
		t.Fatalf("early vs hold = %+v", got)
	}
	g := got.Trades[0] // NOC sorts first
	if g.Underlying != "NOC" || !g.Gap || g.Diff != "" || g.Hold != "" {
		t.Errorf("gap trade = %+v", g)
	}
	if len(got.Totals) != 1 || got.Totals[0].Count != 1 || got.Totals[0].Diff != "300.0000" {
		t.Errorf("totals = %+v", got.Totals)
	}
}
