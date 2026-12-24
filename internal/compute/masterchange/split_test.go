package masterchange_test

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/masterchangeapi"
)

// covers: A5
func TestSplitGuard(t *testing.T) {
	t.Parallel()
	// The other holding of 10000 does not move; prev is 100 shares worth 10000.
	other := sh("OTHER CORP", "888888101", 10, 10000)
	tests := []struct {
		name          string
		shares, value int64
		action        masterchangeapi.Action
		t             string
		reason        masterchangeapi.Reason
	}{
		{"2 for 1", 200, 10000, masterchangeapi.ActionUnchanged, "0.000000", masterchangeapi.ReasonSplit},
		{"factor within 1%", 202, 10000, masterchangeapi.ActionUnchanged, "0.000000", masterchangeapi.ReasonSplit},
		{"reverse 1 for 4", 25, 10000, masterchangeapi.ActionUnchanged, "0.000000", masterchangeapi.ReasonSplit},
		{"50 for 1", 5000, 10000, masterchangeapi.ActionUnchanged, "0.000000", masterchangeapi.ReasonSplit},
		{"value factor at the low end", 200, 6500, masterchangeapi.ActionUnchanged, "0.000000", masterchangeapi.ReasonSplit},
		{"value factor at the high end", 200, 13500, masterchangeapi.ActionUnchanged, "0.000000", masterchangeapi.ReasonSplit},
		// Doubled at the same price: a purchase of 100 shares at 100, over V 20000 + 10000.
		{"doubled by buying", 200, 20000, masterchangeapi.ActionAdd, "0.333333", ""},
		// 100 more at 67.505 over 23501.
		{"value factor above", 200, 13501, masterchangeapi.ActionAdd, "0.287243", ""},
		// Factor 2.03 is too far from 2: 103 more at 10000/203 over 20000.
		{"factor off", 203, 10000, masterchangeapi.ActionAdd, "0.253695", ""},
		// Factor 51 is above the range: 5000 more at 10000/5100 over 20000.
		{"factor too large", 5100, 10000, masterchangeapi.ActionAdd, "0.490196", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := compute(t, masterchangeapi.Input{Quarters: quarters(
				one(other, sh("SPLIT CORP", "111111101", 100, 10000)),
				one(other, sh("SPLIT CORP", "111111101", tt.shares, tt.value)),
			)})
			checkChanges(t, got.Quarters[1], want{"111111", tt.action, tt.t, tt.reason})
		})
	}
}
