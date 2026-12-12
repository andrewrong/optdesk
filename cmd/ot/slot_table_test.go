package main

import (
	"context"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/sched"
)

// refCal is Friday 2026-11-06 of both markets: New York 09:30-16:00 EST, Tokyo 09:00-15:30 JST.
type refCal struct{}

func (refCal) Session(_ context.Context, id string, day contracts.Day) (clock.Session, error) {
	s := clock.Session{CalendarID: id, Day: day}
	if day != "2026-11-06" {
		return s, nil
	}
	s.IsSession = true
	if id == "XNYS" {
		s.OpenAt, s.CloseAt = time.Date(2026, 11, 6, 14, 30, 0, 0, time.UTC), time.Date(2026, 11, 6, 21, 0, 0, 0, time.UTC)
	} else {
		s.OpenAt, s.CloseAt = time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 6, 6, 30, 0, 0, time.UTC)
	}
	return s, nil
}

func (refCal) NextSession(context.Context, string, contracts.Day) (clock.Session, error) {
	return clock.Session{}, nil
}

// The slots of the market jobs on the reference weekday, local "HH:MM" by instance id. They are the run times before
// the schedule and the pages shared one source; none of them may move.
var refMarketSlots = map[string]string{
	"bars_refresh": "16:10", "bars_refresh_jp": "15:40", "recon_bars": "16:30", "recon_bars_jp": "16:00",
	"iv_history": "16:10", "iv_history_jp": "15:40", "underlying_resolve": "16:45", "underlying_resolve_jp": "16:15",
	"earnings_refresh": "16:30", "earnings_refresh_jp": "16:00", "dividend_capture": "16:30", "dividend_capture_jp": "16:00",
	"compute_figures": "16:20", "compute_figures_jp": "15:50", "position_marks": "16:40", "position_marks_jp": "16:10",
	"book_risk": "16:45", "book_risk_jp": "16:15", "data_check": "18:00", "data_check_jp": "17:30",
}

// The due time and zone the data health page shows for each job that has one.
var refPageSlots = map[string][2]string{
	"fred_series": {"07:30", "America/New_York"}, "fundamentals": {"08:00", "America/New_York"},
	"compute_figures": {"16:20", "America/New_York"}, "compute_figures_jp": {"15:50", "Asia/Tokyo"},
	"account_capture": {"16:30", "America/New_York"}, "position_marks": {"16:40", "America/New_York"},
	"position_marks_jp": {"16:10", "Asia/Tokyo"}, "option_eod": {"13:00", "America/New_York"},
	"option_eod_jp": {"15:15", "Asia/Tokyo"}, "option_eod_index": {"15:45", "America/New_York"},
	"underlying_resolve": {"16:45", "America/New_York"}, "underlying_resolve_jp": {"16:15", "Asia/Tokyo"},
	"iv_history": {"16:10", "America/New_York"}, "iv_history_jp": {"15:40", "Asia/Tokyo"},
	"bars_refresh": {"16:10", "America/New_York"}, "bars_refresh_jp": {"15:40", "Asia/Tokyo"},
	"option_open": {"09:35", "America/New_York"}, "option_open_jp": {"09:05", "Asia/Tokyo"},
	"option_open_plan": {"08:45", "America/New_York"}, "option_open_plan_jp": {"08:15", "Asia/Tokyo"},
	"option_open_resolve": {"17:00", "America/New_York"}, "option_open_resolve_jp": {"16:30", "Asia/Tokyo"},
	"option_open_resolve_gap": {"08:00", "America/New_York"}, "option_ledger": {"05:00", "America/New_York"},
	"macro_events": {"06:00", "America/New_York"}, "recon_bars": {"16:30", "America/New_York"},
	"recon_bars_jp": {"16:00", "Asia/Tokyo"},
}

// scheduledLocal is the local "HH:MM" of the start the scheduler gives the slot on the reference weekday.
func scheduledLocal(t *testing.T, id, cal, zone string, offset time.Duration) string {
	t.Helper()
	slot := runner.Slot{JobID: id, CalendarID: cal, Anchor: "session_close", Offset: offset}
	from := time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC)
	starts, err := sched.NextStarts(context.Background(), refCal{}, []runner.Slot{slot}, from, 1)
	if err != nil || len(starts) != 1 {
		t.Fatalf("%s: starts %v, err %v", id, starts, err)
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		t.Fatal(err)
	}
	return starts[0].At.In(loc).Format("15:04")
}

func TestProductionSlotTableUnchanged(t *testing.T) {
	t.Parallel()
	got := map[string]string{}
	for base := range marketJobs {
		for _, m := range marketsOf(base) {
			got[m.ID] = scheduledLocal(t, m.ID, m.Calendar, m.Zone, m.Offset)
		}
	}
	for id, want := range refMarketSlots {
		if got[id] != want {
			t.Errorf("%s runs at %s, want %s", id, got[id], want)
		}
	}
	if len(got) != len(refMarketSlots) {
		t.Errorf("%d market instances, the table has %d", len(got), len(refMarketSlots))
	}
	pages := map[string][2]string{}
	for _, j := range dataHealthJobs() {
		if j.DueAt != "" {
			pages[j.ID] = [2]string{j.DueAt, j.Zone}
		}
	}
	for id, want := range refPageSlots {
		if pages[id] != want {
			t.Errorf("page slot of %s is %v, want %v", id, pages[id], want)
		}
	}
	if len(pages) != len(refPageSlots) {
		t.Errorf("%d jobs with a page slot, the table has %d", len(pages), len(refPageSlots))
	}
}

// The due time of each market job on the data health page is the start the scheduler gives it, for the instances
// the pages show a time for, and for position_marks as the production constructor assembles it.
func TestDataHealthSlotsMatchScheduler(t *testing.T) {
	t.Parallel()
	pages := map[string]string{}
	for _, j := range dataHealthJobs() {
		pages[j.ID] = j.DueAt
	}
	shown := 0
	for base := range marketJobs {
		for _, m := range marketsOf(base) {
			if pages[m.ID] == "" {
				continue
			}
			shown++
			if want := scheduledLocal(t, m.ID, m.Calendar, m.Zone, m.Offset); pages[m.ID] != want {
				t.Errorf("%s: the page shows %s, the scheduler starts it at %s", m.ID, pages[m.ID], want)
			}
		}
	}
	if shown == 0 {
		t.Fatal("no market job shows a due time")
	}
	cal, _, _, off := assembledMarks(t).(runner.Scheduled).Schedule()
	if want := scheduledLocal(t, "position_marks", cal, "America/New_York", off); pages["position_marks"] != want {
		t.Errorf("position_marks: the page shows %s, the assembled job starts at %s", pages["position_marks"], want)
	}
}
