package liquidityflow_test

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/compute/liquidityflow"
	"github.com/andrewrong/optdesk/internal/compute/liquidityflowapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

const (
	prevDay contracts.Day = "2026-12-02"
	curDay  contracts.Day = "2026-12-09"
	million               = int64(1_000_000)
)

var stored = time.Date(2026, 12, 11, 21, 30, 0, 0, time.UTC)

// week builds a Wednesday from values in millions USD, in the order of FlowSeries.
func week(day contracts.Day, millions ...int64) liquidityflowapi.Week {
	w := liquidityflowapi.Week{}
	for i, s := range liquidityflowapi.FlowSeries {
		w[s] = liquidityflowapi.Observation{Series: s, Day: day, Value: millions[i] * million, IngestedAt: stored}
	}
	return w
}

// A worked week by hand (millions USD): assets +10000, TGA +30000 (-), foreign pool +5000 (-),
// other repo -25000 (+25000), currency +2000 (-); reserves 3000000 -> 2997900 = -2100, residual -100.
func workedInput() liquidityflowapi.Input {
	//             WALCL    WRBWFRBL WDTGAL  WLRRAL  WLRRAFOIAL WLFN
	prev := week(prevDay, 6600000, 3000000, 800000, 500000, 340000, 2400000)
	cur := week(curDay, 6610000, 2997900, 830000, 480000, 345000, 2402000)
	return liquidityflowapi.Input{Prev: prevDay, Cur: curDay, PrevWeek: prev, CurWeek: cur}
}

func TestLiquidityFlowSumsToReserveChange(t *testing.T) {
	t.Parallel()
	// covers: A1
	r := liquidityflow.Explain(workedInput())
	if !r.Available {
		t.Fatalf("unavailable: %+v", r)
	}
	want := map[string]int64{
		"WALCL": 10000, "WDTGAL": -30000, "WLRRAFOIAL": -5000, "WLRRAL-WLRRAFOIAL": 25000, "WLFN": -2000, "residual": -100,
	}
	if len(r.Terms) != len(want) {
		t.Fatalf("terms %+v", r.Terms)
	}
	var sum int64
	for _, tm := range r.Terms {
		sum += tm.Contribution
		if w, ok := want[tm.Series]; !ok || tm.Contribution != w*million {
			t.Errorf("term %s = %d", tm.Series, tm.Contribution)
		}
	}
	if r.ReserveChange != -2100*million || sum != r.ReserveChange || r.Residual != -100*million {
		t.Fatalf("change %d sum %d residual %d", r.ReserveChange, sum, r.Residual)
	}
	if r.FormulaVersion != liquidityflowapi.FormulaVersion || !r.Reliable {
		t.Fatalf("version %q reliable %v", r.FormulaVersion, r.Reliable)
	}
}

func TestLiquidityFlowAssetsUp(t *testing.T) {
	t.Parallel()
	// covers: A2
	r := liquidityflow.Explain(workedInput())
	if r.Terms[0].Series != "WALCL" || r.Terms[0].Contribution != 10000*million {
		t.Fatalf("assets term %+v", r.Terms[0])
	}
	if !strings.Contains(r.Sentence, "美联储资产增加100.00亿美元") || !strings.Contains(r.Sentence, "放水") {
		t.Fatalf("sentence %q", r.Sentence)
	}
	// Assets down: the same input mirrored says shrinking, not 放水.
	in := workedInput()
	in.CurWeek["WALCL"] = liquidityflowapi.Observation{Series: "WALCL", Day: curDay, Value: 6590000 * million, IngestedAt: stored}
	d := liquidityflow.Explain(in)
	if d.Terms[0].Contribution != -10000*million || strings.Contains(d.Sentence, "放水") || !strings.Contains(d.Sentence, "缩表") {
		t.Fatalf("down: %+v %q", d.Terms[0], d.Sentence)
	}
}

func TestLiquidityFlowMissingInput(t *testing.T) {
	t.Parallel()
	// covers: A3
	missing := workedInput()
	delete(missing.CurWeek, "WDTGAL")
	skewed := workedInput()
	o := skewed.PrevWeek["WLFN"]
	o.Day = "2026-12-03"
	skewed.PrevWeek["WLFN"] = o
	notWed := workedInput()
	notWed.Cur = "2026-12-10"
	tests := []struct {
		name   string
		in     liquidityflowapi.Input
		reason string
		gaps   []liquidityflowapi.Gap
	}{
		{"missing", missing, "input_gap", []liquidityflowapi.Gap{{Series: "WDTGAL", Week: "cur", Why: "missing"}}},
		{"other day", skewed, "input_gap", []liquidityflowapi.Gap{{Series: "WLFN", Week: "prev", Why: "day_mismatch"}}},
		{"not a wednesday", notWed, "not_adjacent_wednesdays", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := liquidityflow.Explain(tc.in)
			if r.Available || r.Reason != tc.reason || len(r.Terms) != 0 || !reflect.DeepEqual(r.Gaps, tc.gaps) {
				t.Fatalf("%+v", r)
			}
			for _, g := range tc.gaps {
				if !strings.Contains(r.Sentence, g.Series) || !strings.Contains(r.Sentence, "不可用") {
					t.Errorf("sentence %q", r.Sentence)
				}
			}
		})
	}
}

func TestLiquidityFlowLargeResidual(t *testing.T) {
	t.Parallel()
	// covers: A4
	// Reserves 3000000 -> 2999000 is -1000 while the identity terms add to -2000: residual +1000, 100% of the change.
	big := workedInput()
	big.CurWeek["WRBWFRBL"] = liquidityflowapi.Observation{Series: "WRBWFRBL", Day: curDay, Value: 2999000 * million, IngestedAt: stored}
	tests := []struct {
		name  string
		in    liquidityflowapi.Input
		ratio float64
		want  bool
	}{
		{"default 25%, residual 4.8%", workedInput(), 0, true},
		{"default 25%, residual 100%", big, 0, false},
		{"exactly at the ratio is reliable", withRatio(big, 1.0), 1.0, true},
		{"configured 50%", withRatio(big, 0.5), 0.5, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := liquidityflow.Explain(tc.in)
			if r.Reliable != tc.want {
				t.Fatalf("reliable %v, residual %d change %d", r.Reliable, r.Residual, r.ReserveChange)
			}
			if !tc.want && !strings.Contains(r.Sentence, "不可靠") {
				t.Errorf("sentence %q", r.Sentence)
			}
		})
	}
}

func withRatio(in liquidityflowapi.Input, ratio float64) liquidityflowapi.Input {
	in.MaxResidualRatio = ratio
	return in
}

func TestLiquidityFlowLevels(t *testing.T) {
	t.Parallel()
	in := workedInput()
	in.Levels = liquidityflowapi.Week{
		"RRPONTSYD":      {Series: "RRPONTSYD", Day: curDay, Value: 130_000 * million, IngestedAt: stored},
		"TLAACBW027SBOG": {Series: "TLAACBW027SBOG", Day: "2026-12-02", Value: 24_000_000 * million, IngestedAt: stored},
	}
	l := liquidityflow.Explain(in).Levels
	if l.Reserves.Value != 2997900*million || !l.ONRRPOK || l.ONRRP.Value != 130_000*million || !l.ReservesOverAssetsOK ||
		l.BankAssets.Day != "2026-12-02" || l.ReservesOverAssets < 12.491 || l.ReservesOverAssets > 12.492 {
		t.Fatalf("levels %+v", l)
	}
	if bare := liquidityflow.Explain(workedInput()).Levels; bare.ONRRPOK || bare.ReservesOverAssetsOK {
		t.Fatalf("no input, no level: %+v", bare)
	}
}
