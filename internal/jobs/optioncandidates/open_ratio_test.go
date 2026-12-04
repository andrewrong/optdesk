package optioncandidates

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
)

func TestOpenChainChosenByUsableRatio(t *testing.T) {
	t.Parallel()
	// covers: A4
	tests := []struct {
		name     string
		usable   int // of 10 expected puts
		wantDay  contracts.Day
		wantOpen bool
	}{
		{"9 of 10 usable is the open chain", 9, runDay, true},
		{"10 of 10 usable is the open chain", 10, runDay, true},
		{"8 of 10 usable falls back to eod", 8, priorDay, false},
		{"1 of 10 usable falls back to eod", 1, priorDay, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := newSrcEnv()
			e.underlying(7, "ABC")
			for i := range 10 {
				id := 11 + i
				e.put(7, int64(id), "90")
				status, bid, ask := 1, 2.0, 2.1
				if i >= tc.usable {
					status, bid, ask = 5, 0, 0 // the broker did not answer: expected, not collected
				}
				e.open = append(e.open, openRowOf(7, id, status, bid, ask))
				e.eod = append(e.eod, eodRowOf(7, id, "2026-11-06", 1.5, 1.6, 40))
			}
			e.run(t, true, entryFor("ABC", "cik:1", "91.5"))
			if in := e.inputOf("ABC"); in.ChainDay != tc.wantDay {
				t.Fatalf("chain day %s, want %s", in.ChainDay, tc.wantDay)
			}
		})
	}
}
