package option_candidates_page

import (
	"context"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/candidatecur"
)

// weekdayCal trades Monday to Friday: XTKS opens 09:00 JST, XNYS at 14:30 UTC.
type weekdayCal struct{}

func (weekdayCal) Session(_ context.Context, id string, day contracts.Day) (Session, error) {
	d, err := time.Parse("2006-01-02", string(day))
	if err != nil {
		return Session{}, err
	}
	if wd := d.Weekday(); wd == time.Saturday || wd == time.Sunday {
		return Session{}, nil
	}
	if id == "XTKS" {
		return Session{IsSession: true, OpenAt: time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)}, nil
	}
	return Session{IsSession: true, OpenAt: time.Date(d.Year(), d.Month(), d.Day(), 14, 30, 0, 0, time.UTC)}, nil
}

func staleOf(t *testing.T, c Config, day contracts.Day, now time.Time) string {
	t.Helper()
	c.Calendar = weekdayCal{}
	vm, err := buildModel(context.Background(), c, nil, day, now)
	if err != nil {
		t.Fatal(err)
	}
	if vm.Stale == nil {
		return ""
	}
	return vm.Stale.Text
}

func TestStaleUsesSessionCalendar(t *testing.T) {
	t.Parallel()
	// covers: A1
	c, _ := jpConfig(t)
	c.Candidates = fakeReader{}
	c.CandCur = &fakeCur{rows: map[string][]candidatecur.Row{"2026-12-18/short_put/JPY": loadJPRows(t)}}
	// Saturday 2026-12-19 00:10 JST; the latest Tokyo session is Friday 12-18.
	now := time.Date(2026, 12, 18, 15, 10, 0, 0, time.UTC)
	if got := staleOf(t, c, "2026-12-18", now); got != "" {
		t.Fatalf("stale text = %q, want none", got)
	}
}

func usStaleConfig() Config {
	c := Config{RunID: "r1", BuildID: "b1", Scope: "s1", Zone: time.UTC}
	c.Candidates = fakeReader{rows: map[string][]store.Candidate{"2026-12-17/short_put": {cand("short_put", 1, "ok")}}}
	return c
}

func TestStaleBeforeScheduledRun(t *testing.T) {
	t.Parallel()
	// covers: A2
	// XNYS opens 14:30 UTC, the job runs 5 minutes later: at 14:32 the 12-17 row is still current.
	if got := staleOf(t, usStaleConfig(), "2026-12-18", time.Date(2026, 12, 18, 14, 32, 0, 0, time.UTC)); got != "" {
		t.Fatalf("before the run: stale text = %q, want none", got)
	}
	if got := staleOf(t, usStaleConfig(), "2026-12-18", time.Date(2026, 12, 18, 14, 36, 0, 0, time.UTC)); got == "" {
		t.Fatal("after the run with no row of the day: want a stale text")
	}
}
