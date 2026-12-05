package optioncandidates

import (
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// covers: A6
// An open put whose open interest no eod row of the lookback has is blocked no_open_interest, not passed as 0; a
// captured 0 stays 0 and meets min_open_interest; an eod row with no open interest is missing too.
func TestMissingOpenInterestRejected(t *testing.T) {
	t.Parallel()
	nilOI := eodRowOf(7, 11, "2026-11-06", 1.7, 1.8, 0)
	nilOI.OpenInterest = nil
	cases := []struct {
		name     string
		withOpen bool
		eod      []contracts.OptionEod
		want     string
	}{
		{"open, no eod row", true, nil, "no_open_interest"},
		{"open, eod row without a value", true, []contracts.OptionEod{nilOI}, "no_open_interest"},
		{"open, captured zero", true, []contracts.OptionEod{eodRowOf(7, 11, "2026-11-06", 1.7, 1.8, 0)}, "low_open_interest"},
		{"open, captured 40", true, []contracts.OptionEod{eodRowOf(7, 11, "2026-11-06", 1.7, 1.8, 40)}, ""},
		{"eod chain, no value", false, []contracts.OptionEod{nilOI}, "no_open_interest"},
		{"eod chain, captured zero", false, []contracts.OptionEod{eodRowOf(7, 11, "2026-11-06", 1.7, 1.8, 0)}, "low_open_interest"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := newSrcEnv()
			e.underlying(7, "ABC")
			e.put(7, 11, "90")
			e.eod = tc.eod
			if tc.withOpen {
				o := openRowOf(7, 11, 1, 2.00, 2.05)
				o.SessionDay, o.ReceivedAt = sd("2026-11-09"), fixedClock{}.Now().Add(-time.Minute)
				e.open = []contracts.OptionOpen{o}
			}
			e.run(t, tc.withOpen, entryFor("ABC", "cik:1", "91.5"))
			r := e.rowOf(t, 11)
			for _, reason := range []string{"no_open_interest", "low_open_interest"} {
				if got := strings.Contains(r.Gates, `"reason":"`+reason+`"`); got != (reason == tc.want) {
					t.Errorf("gates %s: %s present %v, want %v", r.Gates, reason, got, reason == tc.want)
				}
			}
		})
	}
}
