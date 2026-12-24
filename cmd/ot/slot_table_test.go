package main

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/sched"
)

// refDay is the reference weekday.
const refDay contracts.Day = "2026-11-09"

// refDayCal is the calendar of the reference weekday, Monday 2026-11-09 (the one session day of both markets, New
// York on standard time): XNYS 09:30-16:00 EST (14:30-21:00 UTC), XTKS 09:00-15:30 JST (00:00-06:30 UTC).
type refDayCal struct{}

func (refDayCal) Session(_ context.Context, id string, d contracts.Day) (clock.Session, error) {
	t, _ := time.Parse(time.DateOnly, string(d))
	s := clock.Session{CalendarID: id, Day: d, IsSession: d == refDay}
	if !s.IsSession {
		return s, nil
	}
	switch id {
	case "XNYS":
		s.OpenAt, s.CloseAt = t.Add(14*time.Hour+30*time.Minute), t.Add(21*time.Hour)
	case "XTKS":
		s.OpenAt, s.CloseAt = t, t.Add(6*time.Hour+30*time.Minute)
	default:
		return clock.Session{}, fmt.Errorf("unknown calendar %q", id)
	}
	return s, nil
}

func (refDayCal) NextSession(context.Context, string, contracts.Day) (clock.Session, error) {
	return clock.Session{}, nil
}

// productionRuleJobs is every scheduled production job, one value per job id.
func productionRuleJobs(t *testing.T) map[string]contracts.Job {
	t.Helper()
	out := map[string]contracts.Job{}
	for _, j := range marketRuleJobs(t) {
		out[j.ID()] = j
	}
	for _, j := range optionRuleJobs(t) {
		out[j.ID()] = j
	}
	for _, j := range remainingRuleJobs(t) {
		out[j.ID()] = j
	}
	return out
}

// slotLine is the starts of a job on the reference day as "first last count", in UTC.
func slotLine(t *testing.T, j contracts.Job) string {
	t.Helper()
	r := runner.RulesOf(j)
	slot := runner.Slot{JobID: j.ID(), CalendarID: r.Calendar, Anchor: r.Anchor, Zone: r.Zone, Offset: r.Offset, Every: r.Every, Span: r.Span}
	from := time.Date(2026, 11, 8, 0, 0, 0, 0, time.UTC)
	starts, err := sched.NextStarts(t.Context(), refDayCal{}, []runner.Slot{slot}, from, 3)
	if err != nil {
		t.Fatalf("%s: %v", j.ID(), err)
	}
	if len(starts) == 0 {
		return "none"
	}
	f := func(s sched.Start) string { return s.At.UTC().Format("01-02T15:04") }
	return fmt.Sprintf("%s %s %d", f(starts[0]), f(starts[len(starts)-1]), len(starts))
}

// refSlots is, per production job, the first and the last start on the reference day (UTC, month-day and time) and the number of
// starts, as the scheduler read them before the jobs declared their rules in one place: written out by hand.
var refSlots = map[string]string{
	"account_capture":         "11-09T21:30 11-09T21:30 1",
	"bars_refresh":            "11-09T21:10 11-09T21:10 1",
	"bars_refresh_jp":         "11-09T06:40 11-09T06:40 1",
	"book_risk":               "11-09T21:45 11-09T21:45 1",
	"book_risk_jp":            "11-09T07:15 11-09T07:15 1",
	"calendar_hours_jp":       "11-08T23:40 11-08T23:40 1",
	"calendar_hours_us":       "11-09T14:10 11-09T14:10 1",
	"calendar_refresh":        "11-09T14:00 11-09T14:00 1",
	"compute_figures":         "11-09T21:20 11-09T21:20 1",
	"compute_figures_jp":      "11-09T06:50 11-09T06:50 1",
	"data_check":              "11-09T23:00 11-09T23:00 1",
	"data_check_jp":           "11-09T08:30 11-09T08:30 1",
	"dividend_capture":        "11-09T21:30 11-09T21:30 1",
	"dividend_capture_jp":     "11-09T07:00 11-09T07:00 1",
	"earnings_refresh":        "11-09T21:30 11-09T21:30 1",
	"earnings_refresh_jp":     "11-09T07:00 11-09T07:00 1",
	"fred_series":             "11-09T12:30 11-09T12:30 1",
	"fundamentals":            "11-09T13:00 11-09T13:00 1",
	"fx_intraday":             "11-09T14:30 11-09T20:30 13",
	"fx_refresh":              "11-09T21:15 11-09T21:15 1",
	"iv_history":              "11-09T21:10 11-09T21:10 1",
	"iv_history_jp":           "11-09T06:40 11-09T06:40 1",
	"macro_events":            "11-09T11:00 11-09T11:00 1",
	"master_filings":          "11-09T13:30 11-09T13:30 1",
	"option_candidates":       "11-09T14:35 11-09T14:35 1",
	"option_candidates_jp":    "11-09T00:05 11-09T00:05 1",
	"option_eod":              "11-09T18:00 11-09T18:00 1",
	"option_eod_index":        "11-09T20:45 11-09T20:45 1",
	"option_eod_jp":           "11-09T06:15 11-09T06:15 1",
	"option_ledger":           "11-10T10:00 11-10T10:00 1",
	"option_list_preopen":     "11-09T11:15 11-09T11:15 1",
	"option_list_preopen_jp":  "11-09T00:00 11-09T00:00 1",
	"option_list_zone":        "11-09T13:15 11-09T13:15 1",
	"option_open":             "11-09T14:35 11-09T14:35 1",
	"option_open_jp":          "11-09T00:05 11-09T00:05 1",
	"option_open_plan":        "11-09T13:45 11-09T13:45 1",
	"option_open_plan_jp":     "11-08T23:15 11-08T23:15 1",
	"option_open_resolve":     "11-09T22:00 11-09T22:00 1",
	"option_open_resolve_gap": "11-09T13:00 11-09T13:00 1",
	"option_open_resolve_jp":  "11-09T07:30 11-09T07:30 1",
	"position_marks":          "11-09T21:40 11-09T21:40 1",
	"position_marks_jp":       "11-09T07:10 11-09T07:10 1",
	"quote_snapshot":          "11-09T14:45 11-09T20:30 24",
	"recon_bars":              "11-09T21:30 11-09T21:30 1",
	"recon_bars_jp":           "11-09T07:00 11-09T07:00 1",
	"spot_refresh_jp":         "11-09T00:00 11-09T06:31 392",
	"spot_refresh_us":         "11-09T14:30 11-09T21:01 392",
	"statement_capture":       "11-10T11:00 11-10T11:00 1",
	"underlying_resolve":      "11-09T21:45 11-09T21:45 1",
	"underlying_resolve_jp":   "11-09T07:15 11-09T07:15 1",
}

// refDueAt is the due time ("HH:MM", local) the data health page shows for each job of the table before the change.
var refDueAt = map[string]string{
	"fred_series":             "07:30",
	"fundamentals":            "08:00",
	"compute_figures":         "16:20",
	"compute_figures_jp":      "15:50",
	"option_candidates":       "",
	"book_risk":               "",
	"book_risk_jp":            "",
	"account_capture":         "16:30",
	"statement_capture":       "",
	"position_marks":          "16:40",
	"position_marks_jp":       "16:10",
	"earnings_refresh":        "",
	"earnings_refresh_jp":     "",
	"dividend_capture":        "",
	"dividend_capture_jp":     "",
	"option_eod":              "13:00",
	"option_eod_jp":           "15:15",
	"option_eod_index":        "15:45",
	"option_candidates_jp":    "",
	"quote_snapshot":          "",
	"calendar_refresh":        "",
	"calendar_hours_us":       "",
	"calendar_hours_jp":       "",
	"underlying_resolve":      "16:45",
	"underlying_resolve_jp":   "16:15",
	"fx_refresh":              "",
	"fx_intraday":             "",
	"iv_history":              "16:10",
	"iv_history_jp":           "15:40",
	"option_list_preopen":     "",
	"option_list_zone":        "",
	"option_list_preopen_jp":  "",
	"bars_refresh":            "16:10",
	"bars_refresh_jp":         "15:40",
	"spot_refresh_us":         "",
	"spot_refresh_jp":         "",
	"option_open":             "09:35",
	"option_open_jp":          "09:05",
	"option_open_plan":        "08:45",
	"option_open_plan_jp":     "08:15",
	"option_open_resolve":     "17:00",
	"option_open_resolve_jp":  "16:30",
	"option_open_resolve_gap": "08:00",
	"option_ledger":           "05:00",
	"macro_events":            "06:00",
	"master_filings":          "",
	"recon_bars":              "16:30",
	"recon_bars_jp":           "16:00",
	"data_check":              "",
	"data_check_jp":           "",
}

// The start instants of every production job on the reference weekday and the due times of the pages are the
// reference tables, whatever way the jobs declare their rules.
func TestProductionSlotTableUnchanged(t *testing.T) {
	t.Parallel()
	jobs := productionRuleJobs(t)
	for id, want := range refSlots {
		j, ok := jobs[id]
		if !ok {
			t.Errorf("%s is not built", id)
			continue
		}
		if got := slotLine(t, j); got != want {
			t.Errorf("%s starts %q, want %q", id, got, want)
		}
	}
	if len(jobs) != len(refSlots) {
		t.Errorf("%d jobs built, the table has %d", len(jobs), len(refSlots))
	}
	pages := dataHealthJobs()
	for _, d := range pages {
		if want, ok := refDueAt[d.ID]; !ok || d.DueAt != want {
			t.Errorf("page due time of %s is %q, want %q (listed %v)", d.ID, d.DueAt, want, ok)
		}
	}
	if len(pages) != len(refDueAt) {
		t.Errorf("%d jobs on the page, the table has %d", len(pages), len(refDueAt))
	}
}
