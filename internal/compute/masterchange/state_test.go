package masterchange_test

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/masterchangeapi"
)

// turns makes quarters of two companies that start at 500 shares of 1 dollar each. Each move sells that many
// shares of one and buys as many of the other, so the activity of the quarter is 2 x move / 1000.
func turns(moves ...int64) []masterchangeapi.Quarter {
	a := int64(500)
	book := func() []masterchangeapi.Filing {
		return one(sh("ALPHA CORP", "111111101", a, a), sh("BETA CORP", "222222101", 1000-a, 1000-a))
	}
	filings := [][]masterchangeapi.Filing{book()}
	for i, m := range moves {
		if i%2 == 1 {
			m = -m
		}
		a -= m
		filings = append(filings, book())
	}
	return quarters(filings...)
}

// covers: A7
func TestManagerState(t *testing.T) {
	t.Parallel()
	const na = masterchangeapi.StateUnavailable
	const big, adjusted, steady = masterchangeapi.StateBigShift, masterchangeapi.StateAdjusted, masterchangeapi.StateSteady
	tests := []struct {
		name  string
		moves []int64
		a, m  string // of the last quarter
		state masterchangeapi.State
	}{
		{"three quarters before are too few", []int64{10, 10, 10, 100}, "0.200000", "", na},
		{"four are enough: median of an even count", []int64{10, 20, 30, 50, 100}, "0.200000", "0.050000", big},
		{"exactly twice M and 0.10", []int64{25, 25, 25, 25, 50}, "0.100000", "0.050000", big},
		{"twice M but under 0.10", []int64{10, 10, 10, 10, 49}, "0.098000", "0.020000", adjusted},
		{"0.10 but under twice M", []int64{40, 40, 40, 40, 79}, "0.158000", "0.080000", adjusted},
		{"exactly 0.03", []int64{10, 10, 10, 10, 15}, "0.030000", "0.020000", adjusted},
		{"under 0.03", []int64{10, 10, 10, 10, 14}, "0.028000", "0.020000", steady},
		// Before: 10, 10, 10, 10, 10, 200, 200, 200, 200. The last eight drop one 10, so M is between 10 and 200.
		{"only the last eight count", []int64{5, 5, 5, 5, 5, 100, 100, 100, 100, 20}, "0.040000", "0.105000", adjusted},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := compute(t, masterchangeapi.Input{Quarters: turns(tt.moves...)})
			q := got.Quarters[len(got.Quarters)-1]
			if q.A != tt.a || q.M != tt.m || q.State != tt.state {
				t.Errorf("got A %q M %q %q, want %q %q %q", q.A, q.M, q.State, tt.a, tt.m, tt.state)
			}
		})
	}
}
