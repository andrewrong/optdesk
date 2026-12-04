package option_candidates_page

import "testing"

// covers: A1
func TestBuyWithoutValueLines(t *testing.T) {
	t.Parallel()
	c, _ := tierScenario("tiers_ok")
	c.Valuation, c.Buy = &fakeValuation{st: valueState(valueEntry("BBB", valueReview()))}, &fakeBuy{price: "50"}
	cs := buildTiersOf(t, c).Companies
	for _, s := range cs {
		if s.Ticker != "BBB" {
			continue
		}
		if s.Valuation == nil || s.Valuation.GateLabel != "Buy price used by the gate" {
			t.Fatalf("valuation = %+v", s.Valuation)
		}
		return
	}
	t.Fatal("no BBB strip")
}
