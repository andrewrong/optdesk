package optioncandidates

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/jobs"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/optioncand"
	"github.com/andrewrong/optdesk/internal/strategy/shortput"
)

// covers: A2
// One run writes option_candidate and strategy_result: for the same short_put contract status and gates are equal,
// also when the quote is 31 minutes old (stale_quote).
func TestShadowMatchesCandidateGates(t *testing.T) {
	t.Parallel()
	runAt := fixedClock{}.Now()
	cases := []struct {
		name  string
		age   time.Duration
		stale bool
	}{
		{"fresh", 5 * time.Minute, false},
		{"stale", 31 * time.Minute, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := quoteAgeEnv(runAt.Add(-tc.age), 1)
			p := compute.CandidateParams{
				MinDTE: 21, MaxDTE: 45, MinBidSize: 1, MaxSpread: "0.10", WideSpreadMax: "0.30", SpreadAbsOk: "0.10",
				MinOpenInterest: 10, DivGuardFactor: "1.0", MaxRateAgeDays: 7, MaxEventAgeSessions: 2, MinReportGapDays: 60,
				EarningsBeforeExpiry: "block", MaxQuoteAgeMinutes: 30, SanityTolerancePct: "0.01",
			}
			s, err := shortput.New(optioncand.New(), p, shortput.Values{CloseMode: "expiry", EarlyKeep: "0.50", EarlyDTE: "21"})
			if err != nil {
				t.Fatal(err)
			}
			results := &fakeResults{}
			st := e.stores(true)
			st.Strategy, st.Results = s, results
			j, err := New(st, e, []jobs.WatchEntry{entryFor("ABC", "cik:1", "91.5")}, fixedClock{})
			if err != nil {
				t.Fatal(err)
			}
			if res := j.Run(context.Background(), runDay, nil); res.Err != nil {
				t.Fatal(res.Err)
			}
			old := e.rowOf(t, 11)
			rows := results.all()
			if len(rows) != 1 {
				t.Fatalf("%d result rows", len(rows))
			}
			got := oldColumns(t, rows[0])
			if got.Status != old.Status || got.Gates != old.Gates {
				t.Errorf("strategy_result %s %s, option_candidate %s %s", got.Status, got.Gates, old.Status, old.Gates)
			}
			if tc.stale && (old.Status != "blocked" || !strings.Contains(got.Gates, "stale_quote")) {
				t.Errorf("stale row: %s %s", got.Status, got.Gates)
			}
		})
	}
}
