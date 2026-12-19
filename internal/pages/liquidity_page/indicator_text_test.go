package liquidity_page

import (
	"strings"
	"testing"
)

// covers: A2
func TestIndicatorZeroChangeHasNoSign(t *testing.T) {
	t.Parallel()
	wed := []string{"2026-11-25", "2026-12-02", "2026-12-09"}
	cases := []struct {
		name string
		vals []float64
		want string
	}{
		{"tiny fall", []float64{-0.40, -0.50, -0.504}, "0.00（"},
		{"tiny rise", []float64{-0.40, -0.50, -0.496}, "0.00（"},
		{"real fall", []float64{-0.40, -0.50, -0.60}, "-0.10（"},
		{"real rise", []float64{-0.40, -0.50, -0.40}, "+0.10（"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			_, rows := buildIndicators(t, fakeReader{"NFCI": seq("NFCI", "index_points", wed, c.vals...)})
			r, _ := byCode(rows, "NFCI")
			if !strings.Contains(r.Change, c.want) || strings.Contains(r.Change, "-0.00") || strings.Contains(r.Change, "+0.00") {
				t.Errorf("change = %q, want %q without a sign on zero", r.Change, c.want)
			}
		})
	}
}
