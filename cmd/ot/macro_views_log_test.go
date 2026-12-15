package main

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// buildMacroOn builds the macro page of day with series rows and the given session reader, returning the page
// body and what the app logged.
func buildMacroOn(t *testing.T, day string, rows map[string]map[string]float64, sessions interface {
	SessionDays(context.Context, string, contracts.Day, contracts.Day) ([]contracts.SessionDay, error)
}) (macroViewBody, string) {
	t.Helper()
	a, errb := testApp(t, "")
	a.profile.Zone = time.UTC
	var writes atomic.Int32
	rd := siteReaders{series: liqSeries{rows: rows, writes: &writes}, macroEvents: fakeHomeEvents{}, sessions: sessions}
	now, _ := time.Parse("2006-01-02", day)
	b, err := buildMacro(t.Context(), a, fakeClock{now.Add(12 * time.Hour)}, day, rd)
	if err != nil {
		t.Fatal(err)
	}
	var m macroViewBody
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m, errb.String()
}

func TestMacroViewsErrorLogged(t *testing.T) {
	t.Parallel()
	// covers: A1
	_, logged := buildMacroOn(t, "2026-12-10", liqStateRows(), failSessions{})
	for _, want := range []string{"WARN", "rd.session_day_r1 unreadable", "2026-12-10"} {
		if !contains(logged, want) {
			t.Fatalf("log lacks %q: %q", want, logged)
		}
	}
}

func TestServeMacroTightnessAvailable(t *testing.T) {
	t.Parallel()
	// covers: A2
	// Series reach back more than the 260 days of the read window, as the stored ones do; DFF's newest day is
	// Thursday 12-10 and the page day is Tuesday 12-15 (3 business days).
	rows := liqStateRows()
	for d, _ := time.Parse("2006-01-02", "2026-01-05"); d.Before(time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)); d = d.AddDate(0, 0, 1) {
		if d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
			continue
		}
		for id, v := range map[string]float64{"SOFR": 4.16, "IORB": 4.15, "DFF": 4.13, "DFEDTARU": 4.25, "RPONTTLD": 0, "RRPONTSYD": 130e9} {
			rows[id][d.Format("2006-01-02")] = v
		}
	}
	m, logged := buildMacroOn(t, "2026-12-15", rows, liqSessions{})
	got := viewKeys(m)["tightness"]
	if contains(got, `"reason"`) || got == "" {
		t.Fatalf("tightness is a gap: %s (log %q)", got, logged)
	}
}
