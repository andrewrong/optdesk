package optioneod

import (
	"reflect"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/broker"
)

// stockSel is the [stock] selection of job_jp.toml: expiries 14..75 days out, 12 strikes.
func stockSel() manifest {
	return manifest{StrikeBand: 0.1, MaxStrikesPerSide: 6, MinDTE: 14, MaxDTE: 75, MaxStrikes: 12}
}

func expiriesOfSel(cs []broker.Contract) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.Expiry)
	}
	return uniq(out)
}

// covers: A1
func TestJpSelectKeepsNearExpiryForBracket(t *testing.T) {
	t.Parallel()
	chain := stockChainOf("4063", []string{"20261116", "20261214", "20270320"}, []string{"3000", "3010"})
	got := expiriesOfSel(selectContracts(chain, underlying{Symbol: "4063", Currency: "JPY"}, "2026-11-09", 3000, stockSel()))
	if want := []string{"20261116", "20261214"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expiries %v, want %v (7 and 35 days out)", got, want)
	}
}

// covers: A2
func TestJpSelectBracketsThirtyDays(t *testing.T) {
	t.Parallel()
	exp := []string{"20261112", "20261116", "20261214", "20270107", "20270320"}
	chain := stockChainOf("4063", exp, []string{"3000", "3010"})
	got := expiriesOfSel(selectContracts(chain, underlying{Symbol: "4063", Currency: "JPY"}, "2026-11-09", 3000, stockSel()))
	// 11-16 is the nearest at or below 30 days, 12-14 the nearest at or above; 01-07 stays by the window.
	if want := []string{"20261116", "20261214", "20270107"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expiries %v, want %v", got, want)
	}
}

// covers: A3
func TestJpSelectRecordsReasonWhenNoBracket(t *testing.T) {
	t.Parallel()
	chain := stockChainOf("1111", []string{"20270107"}, []string{"3000", "3010"})
	r := newStockRig(t, stockWatch(), chain)
	w := &recordingReasons{}
	if _, err := WithReasons(r.job, w); err != nil {
		t.Fatal(err)
	}
	if res := r.run(jpDay, stockKey1); res.Err != nil || res.Returned == 0 {
		t.Fatalf("result %+v", res)
	}
	if len(w.calls) != 1 {
		t.Fatalf("reason writes %d", len(w.calls))
	}
	d := details(w.calls[0].rows)["expiry_bracket"]
	if !strings.HasPrefix(d, "no_bracket_expiry: ") || !strings.Contains(d, "30 days") || !strings.Contains(d, "at or below") {
		t.Fatalf("reason %q", d)
	}
}
