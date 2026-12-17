package optionstruct

import (
	"slices"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
)

func defendParams() compute.StructureParams {
	p := baseParams()
	p.DefendDelta, p.DefendLossMultiple, p.LongHoldOpenDTE = DefaultDefendDelta, DefaultDefendLossMultiple, DefaultLongHoldOpenDTE
	return p
}

// defendCase is a short put of AAPL (spot 100) opened on openedOn at 2.00 and expiring on expiry.
type defendCase struct {
	strike, expiry, openedOn, bid, ask, delta string
	earnings                                  contracts.Day
}

func (c defendCase) eval(t *testing.T) compute.Structure {
	t.Helper()
	p := pos("s1", "P", c.strike, "-1", "2.00")
	p.Expiry, p.OpenedOn = c.expiry, contracts.Day(c.openedOn)
	q := quote("P", c.strike, c.expiry, c.bid, c.ask)
	q.Delta = c.delta
	in := compute.StructureInput{Alias: "acct", Positions: []compute.LedgerPosition{p},
		Quotes: []compute.StructureQuote{q}, AsOf: "2026-11-06", SessionDays: sessionDays}
	if c.earnings != "" {
		in.Earnings = map[string]contracts.Day{"AAPL": c.earnings}
	}
	return firstOf(t, New().Evaluate(in, defendParams()))
}

// calm is an out-of-the-money put, 40 days left, opened 50 days ago, earned 25 percent: no rule asks.
func calm() defendCase {
	return defendCase{strike: "90", expiry: "2026-12-16", openedOn: "2026-09-17", bid: "1.45", ask: "1.55", delta: "-0.20"}
}

func TestDecideDefendItmDelta(t *testing.T) {
	t.Parallel()
	// covers: A1
	if s := calm().eval(t); s.Decide || len(s.DecideReasons) != 0 {
		t.Fatalf("calm put: Decide=%v reasons=%v, want none", s.Decide, s.DecideReasons)
	}
	itm := calm()
	itm.strike, itm.bid, itm.ask, itm.delta = "101", "2.80", "3.00", "-0.40"
	if s := itm.eval(t); !s.Decide || !slices.Equal(s.DecideReasons, []string{"itm"}) {
		t.Errorf("itm put: Decide=%v reasons=%v, want [itm]", s.Decide, s.DecideReasons)
	}
	dl := calm()
	dl.delta = "-0.55"
	if s := dl.eval(t); !s.Decide || !slices.Equal(s.DecideReasons, []string{"delta"}) {
		t.Errorf("delta -0.55: Decide=%v reasons=%v, want [delta]", s.Decide, s.DecideReasons)
	}
	edge := calm()
	edge.delta = "-0.50"
	if s := edge.eval(t); !slices.Equal(s.DecideReasons, []string{"delta"}) {
		t.Errorf("delta -0.50: reasons=%v, want [delta]", s.DecideReasons)
	}
}

func TestDecideDefendLoss(t *testing.T) {
	t.Parallel()
	// covers: A2
	c := calm()
	c.bid, c.ask = "5.90", "6.10" // loss 4.00 of a 2.00 premium: exactly 2 times
	if s := c.eval(t); !s.Decide || !slices.Equal(s.DecideReasons, []string{"loss"}) {
		t.Errorf("loss 2x: Decide=%v reasons=%v, want [loss]", s.Decide, s.DecideReasons)
	}
	c.bid, c.ask = "5.80", "6.00" // loss 3.90: below 2 times
	if s := c.eval(t); s.Decide {
		t.Errorf("loss 1.95x: Decide=true reasons=%v", s.DecideReasons)
	}
}

func TestDecideDefendEarnings(t *testing.T) {
	t.Parallel()
	// covers: A3
	c := calm()
	c.earnings = "2026-11-20"
	if s := c.eval(t); !s.Decide || !slices.Equal(s.DecideReasons, []string{"earnings"}) {
		t.Errorf("report before expiry: Decide=%v reasons=%v, want [earnings]", s.Decide, s.DecideReasons)
	}
	c.earnings = "2026-12-17" // after expiry
	if s := c.eval(t); s.Decide {
		t.Errorf("report after expiry: Decide=true reasons=%v", s.DecideReasons)
	}
	c.earnings = "2026-11-05" // before today
	if s := c.eval(t); s.Decide {
		t.Errorf("report before today: Decide=true reasons=%v", s.DecideReasons)
	}
}

func TestDecideLongHold(t *testing.T) {
	t.Parallel()
	// covers: A4
	long := func(c defendCase) defendCase { c.expiry, c.openedOn = "2027-09-17", "2026-06-01"; return c } // 473 days at opening
	base := long(calm())
	base.strike = "101"
	base.bid, base.ask, base.delta = "2.80", "3.00", "-0.60"
	base.earnings = "2026-11-20"
	s := base.eval(t)
	if !s.LongHold || s.Decide || len(s.DecideReasons) != 0 {
		t.Errorf("long hold itm+delta+earnings: LongHold=%v Decide=%v reasons=%v, want held and quiet", s.LongHold, s.Decide, s.DecideReasons)
	}
	loss := long(calm())
	loss.bid, loss.ask = "5.90", "6.10"
	if s := loss.eval(t); !s.Decide || !slices.Equal(s.DecideReasons, []string{"loss"}) {
		t.Errorf("long hold loss: Decide=%v reasons=%v, want [loss]", s.Decide, s.DecideReasons)
	}
	captured := long(calm())
	captured.bid, captured.ask = "0.55", "0.65"
	if s := captured.eval(t); !s.Decide || !slices.Equal(s.DecideReasons, []string{"capture"}) {
		t.Errorf("long hold earned: Decide=%v reasons=%v, want [capture]", s.Decide, s.DecideReasons)
	}
	near := long(calm())
	near.expiry, near.openedOn = "2026-11-27", "2026-05-01" // 21 days left, 210 at opening
	if s := near.eval(t); !s.LongHold || !slices.Equal(s.DecideReasons, []string{"exit_dte"}) {
		t.Errorf("long hold 21 days: LongHold=%v reasons=%v, want [exit_dte]", s.LongHold, s.DecideReasons)
	}
	short := calm()
	if s := short.eval(t); s.LongHold {
		t.Error("40-day put marked long hold")
	}
}
