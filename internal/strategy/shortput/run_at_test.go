package shortput_test

import (
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/optioncand"
	"github.com/andrewrong/optdesk/internal/strategy"
	"github.com/andrewrong/optdesk/internal/strategy/shortput"
)

// covers: A1
// A quote whose capture ended more than 30 minutes before the run is blocked stale_quote; at 30 minutes it passes.
func TestRunAtReachesQuoteAge(t *testing.T) {
	t.Parallel()
	runAt := time.Date(2026, 11, 9, 21, 30, 0, 0, time.UTC)
	cases := []struct {
		name string
		age  time.Duration
		want string
	}{
		{"at the limit", 30 * time.Minute, "ok"},
		{"over the limit", 31 * time.Minute, "blocked"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := candParams()
			p.MaxQuoteAgeMinutes = 30
			s := newPutWith(t, p)
			snap := baseSnap()
			snap.RunAt = runAt
			snap.Quotes[0].ReceivedAt = runAt.Add(-tc.age)
			snap.Quotes[0].CaptureEndAt = runAt.Add(-tc.age)
			got := s.Evaluate(snap)
			if len(got) != 1 || got[0].Status != tc.want {
				t.Fatalf("got %+v, want status %s", got, tc.want)
			}
			if tc.want != "blocked" {
				return
			}
			found := false
			for _, c := range got[0].Checks {
				if c.Status == "block" && c.Reason == "stale_quote" {
					found = true
				}
			}
			if !found {
				t.Fatalf("no stale_quote in %+v", got[0].Checks)
			}
		})
	}
}

func newPutWith(t *testing.T, p compute.CandidateParams) strategy.Strategy {
	t.Helper()
	s, err := shortput.New(optioncand.New(), p, values())
	if err != nil {
		t.Fatal(err)
	}
	return s
}
