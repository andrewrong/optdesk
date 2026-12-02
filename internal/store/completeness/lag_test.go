package completeness_test

import (
	"testing"

	c "github.com/andrewrong/optdesk/internal/store/completeness"
)

func TestDefaultMaxPublishLag(t *testing.T) {
	t.Parallel()
	tests := []struct {
		class c.Class
		want  c.Lag
	}{
		{c.ClassFREDDaily, c.Lag{Kind: c.LagSessions, N: 5}},
		{c.ClassFREDWeekly, c.Lag{Kind: c.LagSessions, N: 10}},
		{c.ClassFREDMonthly, c.Lag{Kind: c.LagRelease, N: 5, FallbackDays: 60}},
		{c.ClassBars, c.Lag{Kind: c.LagSessions, N: 3}},
		{c.ClassGatewaySnap, c.Lag{Kind: c.LagSessions, N: 1}},
		{c.ClassFlex, c.Lag{Kind: c.LagSessions, N: 3}},
		{c.ClassOptionEOD, c.Lag{Kind: c.LagSessions, N: 3}},
	}
	for _, tc := range tests {
		t.Run(string(tc.class), func(t *testing.T) {
			t.Parallel()
			con := dgs2()
			con.Class = tc.class
			got, ok := con.Lag()
			if !ok || got != tc.want {
				t.Fatalf("lag = %+v ok=%v, want %+v", got, ok, tc.want)
			}
		})
	}
}

func TestMaxPublishLagOverrideAndDeadlines(t *testing.T) {
	t.Parallel()
	con := dgs2()
	if got := con.Deadline("2026-11-02"); got != "2026-11-09" {
		t.Fatalf("daily deadline = %s, want 5 business days after Monday 11-02", got)
	}
	over := c.Lag{Kind: c.LagSessions, N: 1}
	con.MaxPublishLag = &over
	if got := con.Deadline("2026-11-02"); got != "2026-11-03" {
		t.Fatalf("override deadline = %s", got)
	}
	mon := dgs2()
	mon.Class = c.ClassFREDMonthly
	if got := mon.Deadline("2026-09-01"); got != "2026-11-29" {
		t.Fatalf("monthly fallback deadline = %s, want month end 09-30 + 60 days", got)
	}
	mon.Releases = map[c.ObservationDay]c.ObservationDay{"2026-09-01": "2026-10-16"}
	if got := mon.Deadline("2026-09-01"); got != "2026-10-23" {
		t.Fatalf("monthly release deadline = %s, want 5 business days after 10-16", got)
	}
}

func TestDerivedLagIsLatestInput(t *testing.T) {
	t.Parallel()
	con := dgs2()
	con.Class = c.ClassDerived
	con.InputLags = []c.Lag{{Kind: c.LagSessions, N: 1}, {Kind: c.LagSessions, N: 3}}
	if got := con.Deadline("2026-11-02"); got != "2026-11-05" {
		t.Fatalf("derived deadline = %s, want the latest input's (3 sessions)", got)
	}
	con.InputLags = nil
	if err := con.Validate(); err == nil {
		t.Fatal("a derived contract with no input lags has no lag and must be rejected")
	}
}
