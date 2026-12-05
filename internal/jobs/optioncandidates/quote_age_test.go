package optioncandidates

import (
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// quoteAgeEnv is one watched put, quoted by an open row received at the given time, with open interest from the eod
// row of the session before. The clock of the run is 21:30 UTC.
func quoteAgeEnv(receivedAt time.Time, mdt int) *srcEnv {
	e := newSrcEnv()
	e.underlying(7, "ABC")
	e.put(7, 11, "90")
	o := openRowOf(7, 11, 1, 2.00, 2.05)
	o.SessionDay, o.ReceivedAt, o.MarketDataType = sd("2026-11-09"), receivedAt, mdt
	e.open = []contracts.OptionOpen{o}
	e.eod = []contracts.OptionEod{eodRowOf(7, 11, "2026-11-06", 1.7, 1.8, 40)}
	return e
}

// covers: A3
// The run passes its instant and the received_at of the open row to the rule, with max_quote_age_minutes of job.toml:
// an open quote 30 minutes old passes, one 31 minutes old is blocked stale_quote, a frozen one frozen_quote.
func TestRunBlocksStaleAndFrozenOpenQuotes(t *testing.T) {
	t.Parallel()
	runAt := fixedClock{}.Now()
	cases := []struct {
		name string
		age  time.Duration
		mdt  int
		want string // reason in the gates of the row, "" for none
	}{
		{"at the limit", 30 * time.Minute, 1, ""},
		{"over the limit", 31 * time.Minute, 1, "stale_quote"},
		{"frozen", time.Minute, 2, "frozen_quote"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := quoteAgeEnv(runAt.Add(-tc.age), tc.mdt)
			e.run(t, true, entryFor("ABC", "cik:1", "91.5"))
			r := e.rowOf(t, 11)
			for _, reason := range []string{"stale_quote", "frozen_quote"} {
				if got := strings.Contains(r.Gates, reason); got != (reason == tc.want) {
					t.Errorf("gates %s: %s present %v, want %v", r.Gates, reason, got, reason == tc.want)
				}
			}
		})
	}
}
