package computefigures

import (
	"math"
	"strconv"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/rules"
)

// The values the job stored before the input gate, from worked examples: closes alternating 100 and 101 have log
// returns of +-ln(1.01), whose sample deviation over n returns is ln(1.01)*sqrt(n/(n-1)), annualised by sqrt(252);
// the VIX term ratio is 20 over 22. A second run keeps them.
func TestHashGateKeepsValues(t *testing.T) {
	t.Parallel()
	f, b := gateWorld()
	j := gateJob(t, f, b, realFigs(), rules.New())
	runAll(t, j)
	runAll(t, j)
	hv := func(n float64) float64 { return math.Log(1.01) * math.Sqrt(n/(n-1)) * math.Sqrt(252) }
	for _, tc := range []struct {
		name, kind, subj string
		want             float64
	}{
		{hvName, kindUnderlying, "SPY", hv(30)},
		{"market.rv20", kindUnderlying, "SPY", hv(20)},
		{"market.rv60", kindUnderlying, "SPY", hv(60)},
		{"market.rv120", kindUnderlying, "SPY", hv(120)},
		{"market.vix_term_ratio", kindMarket, "VIXCLS", 20.0 / 22},
	} {
		got := reading(t, f, tc.name, tc.kind, tc.subj)
		if got.State != "ok" || got.Value == nil {
			t.Errorf("%s: %+v, want ok", tc.name, got)
			continue
		}
		v, err := strconv.ParseFloat(*got.Value, 64)
		if err != nil || math.Abs(v-tc.want) > 1e-6 {
			t.Errorf("%s = %s, want %.6f", tc.name, *got.Value, tc.want)
		}
	}
}
