package main

import "testing"

func TestCheckTolerance(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		a, b checkField
		same bool
	}{
		{"a dollar price within half a cent", checkField{"close", "190.50", priceTol("USD")}, checkField{"close", "190.504", priceTol("USD")}, true},
		{"a dollar price a cent apart", checkField{"close", "190.50", priceTol("USD")}, checkField{"close", "190.51", priceTol("USD")}, false},
		{"a yen price a tenth apart", checkField{"close", "2500.0", priceTol("JPY")}, checkField{"close", "2500.1", priceTol("JPY")}, false},
		{"a rate within half a unit of the fourth decimal", checkField{"rate", "149.1234", fxTol}, checkField{"rate", "149.12344", fxTol}, true},
		{"a rate a unit of the fourth decimal apart", checkField{"rate", "149.1234", fxTol}, checkField{"rate", "149.1235", fxTol}, false},
		{"a published value of two decimals", checkField{"value", "4.52", -1}, checkField{"value", "4.52", -1}, true},
		{"a published value one digit apart", checkField{"value", "4.52", -1}, checkField{"value", "4.53", -1}, false},
		{"volume is exact", checkField{"volume", "1000", 0}, checkField{"volume", "1001", 0}, false},
		{"a missing volume against a number", checkField{"volume", "-", 0}, checkField{"volume", "5", 0}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := sameValue(tc.a, tc.b); got != tc.same {
				t.Fatalf("sameValue(%v, %v) = %v, want %v", tc.a, tc.b, got, tc.same)
			}
		})
	}
}

func TestDiffRowsSourceDiffers(t *testing.T) {
	t.Parallel()
	row := func(src string) map[string]checkRow {
		return map[string]checkRow{"pair=USDJPY": {Source: src, Fields: []checkField{{"rate", "150.1000", fxTol}}}}
	}
	got := diffRows(row("ibkr_midpoint"), row("fred_h10"))
	if len(got) != 1 || got[0].Kind != "differs" {
		t.Fatalf("diffs %v, want one differing row (same value, another source)", got)
	}
}
