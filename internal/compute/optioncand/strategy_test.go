package optioncand

import (
	"slices"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute"
)

func screenInput(spot string, quotes ...compute.OptionQuote) compute.CandidateInput {
	in := baseInput()
	in.Spot = spot
	in.Quotes = quotes
	return in
}

func deltaQuote(id, strike, bid, delta string) compute.OptionQuote {
	q := putQuote(id, strike, bid, addDays(runDay, 30))
	q.Ask = bid // zero spread, so the quote gate passes
	q.Delta = delta
	return q
}

func TestScreenReasons(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, strike, delta, put string
		want                     []string
	}{
		{"inside", "90", "-0.2", "", nil},
		{"delta too high", "90", "-0.45", "", []string{MarkNotInStrategy, "delta_out:0.45:0.15-0.3"}},
		{"delta too low", "90", "-0.05", "", []string{MarkNotInStrategy, "delta_out:0.05:0.15-0.3"}},
		{"owner bound widens", "90", "-0.45", "0.5", nil},
		{"owner bound narrows", "90", "-0.25", "0.2", []string{MarkNotInStrategy, "delta_out:0.25:0.15-0.2"}},
		{"otm low", "98", "-0.2", "", []string{MarkNotInStrategy, "otm_low:2:5-15"}},
		{"otm high", "80", "-0.2", "", []string{MarkNotInStrategy, "otm_high:20:5-15"}},
		{"no delta", "90", "", "", []string{MarkNotInStrategy, "no_delta"}},
		{"otm before delta", "98", "-0.45", "", []string{MarkNotInStrategy, "otm_low:2:5-15"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := testParams()
			p.PutDeltaMax = tc.put
			rows := New().Evaluate(screenInput("100", deltaQuote("P", tc.strike, "2.00", tc.delta)), p)
			c := only(t, rows)
			got := screenMarks(c.Marks)
			if !slices.Equal(got, tc.want) {
				t.Errorf("marks %v, want %v", c.Marks, tc.want)
			}
		})
	}
}

func TestScreenCapsPerCompanyByYield(t *testing.T) {
	t.Parallel()
	var qs []compute.OptionQuote
	for _, b := range []string{"1.0", "2.0", "3.0", "4.0", "5.0"} {
		qs = append(qs, deltaQuote("P"+b, "90", b, "-0.2"))
	}
	rows := New().Evaluate(screenInput("100", qs...), testParams())
	if len(rows) != 5 {
		t.Fatalf("every row is stored: got %d", len(rows))
	}
	over := map[string]bool{}
	for _, c := range rows {
		if slices.Contains(c.Marks, "over_cap:3") {
			over[c.Bid] = true
			if !slices.Contains(c.Marks, MarkNotInStrategy) {
				t.Errorf("%s: over_cap without not_in_strategy: %v", c.Bid, c.Marks)
			}
		}
	}
	if len(over) != 2 || !over["1.0"] || !over["2.0"] {
		t.Errorf("rows over the cap %v, want the two lowest yields", over)
	}
}

// screenMarks keeps the marks the strategy screen writes.
func screenMarks(marks []string) []string {
	var out []string
	for _, m := range marks {
		for _, head := range []string{MarkNotInStrategy, ReasonOTMLow, ReasonOTMHigh, ReasonNoDelta, ReasonDeltaOut, ReasonOverCap} {
			if strings.HasPrefix(m, head) {
				out = append(out, m)
				break
			}
		}
	}
	return out
}
