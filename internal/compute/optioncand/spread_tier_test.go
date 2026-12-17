package optioncand

import (
	"slices"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute"
)

func tierRow(t *testing.T, bid, ask string) compute.Candidate {
	t.Helper()
	in := baseInput()
	in.Quotes[0].Bid, in.Quotes[0].Ask = bid, ask
	p := testParams()
	p.WideSpreadMax, p.SpreadAbsOk = "0.30", "0.10"
	return only(t, New().Evaluate(in, p))
}

// covers: A1
func TestSpreadTierPassRatioAndAbsolute(t *testing.T) {
	t.Parallel()
	for name, q := range map[string][2]string{
		"within 10 percent of mid": {"2.00", "2.20"},
		"cheap option, 0.10 abs":   {"0.20", "0.30"},
	} {
		c := tierRow(t, q[0], q[1])
		wantGate(t, c, "quote", compute.GatePass, "")
		if slices.Contains(c.Marks, "wide_spread_limit") {
			t.Errorf("%s: marks %v", name, c.Marks)
		}
	}
}

// covers: A2
func TestSpreadTierLimitMarksWideSpread(t *testing.T) {
	t.Parallel()
	c := tierRow(t, "2.00", "2.50") // spread 0.50, 22% of mid 2.25
	wantGate(t, c, "quote", compute.GatePass, "")
	if !slices.Contains(c.Marks, "wide_spread_limit") {
		t.Errorf("marks %v", c.Marks)
	}
}

// covers: A2
func TestSpreadTierLimitNeedsOpenInterest(t *testing.T) {
	t.Parallel()
	in := baseInput()
	in.Quotes[0].Bid, in.Quotes[0].Ask, in.Quotes[0].OpenInterest = "2.00", "2.50", 3
	p := testParams()
	p.WideSpreadMax, p.SpreadAbsOk = "0.30", "0.10"
	c := only(t, New().Evaluate(in, p))
	wantGate(t, c, "quote", compute.GateBlock, "low_open_interest")
}

// covers: A3
func TestSpreadTierBlockAboveWideMax(t *testing.T) {
	t.Parallel()
	c := tierRow(t, "2.00", "3.00") // spread 1.00, 40% of mid 2.50
	wantGate(t, c, "quote", compute.GateBlock, "wide_spread")
	if slices.Contains(c.Marks, "wide_spread_limit") {
		t.Errorf("marks %v", c.Marks)
	}
}

// The page prints the open interest of a limit-tier row; the stored row has no column for it, so the row carries it as a mark.
func TestSpreadTierLimitCarriesOpenInterest(t *testing.T) {
	t.Parallel()
	c := tierRow(t, "2.00", "2.50")
	if !slices.Contains(c.Marks, "open_interest:50") {
		t.Errorf("marks %v", c.Marks)
	}
	if c := tierRow(t, "2.00", "2.20"); slices.Contains(c.Marks, "open_interest:50") {
		t.Errorf("pass tier marks %v", c.Marks)
	}
}

// The page does no arithmetic: the numbers of its order guidance are marks of the row.
func TestSpreadTierLimitCarriesGuidance(t *testing.T) {
	t.Parallel()
	c := tierRow(t, "2.00", "2.60") // strike 100, 30 days: spread 0.60 of mid 2.30
	for _, m := range []string{"wide_spread_pct:26.1", "wide_ann_bid:24.3", "wide_ann_mid:28.0", "wide_limit_price:2.15"} {
		if !slices.Contains(c.Marks, m) {
			t.Errorf("mark %s missing in %v", m, c.Marks)
		}
	}
}
