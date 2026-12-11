package main

import (
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"
)

// wantFourteen is the test's own list of the today-only jobs with their zones (Decision 6); no zone is read
// out of a job, because most jobs carry none in Schedule().
var wantFourteen = map[string]string{
	"fx_intraday":            "America/New_York",
	"account_capture":        "America/New_York",
	"position_marks":         "America/New_York",
	"position_marks_jp":      "Asia/Tokyo",
	"option_eod":             "America/New_York",
	"option_eod_index":       "America/New_York",
	"option_eod_jp":          "Asia/Tokyo",
	"option_candidates_jp":   "Asia/Tokyo",
	"quote_snapshot":         "America/New_York",
	"spot_refresh_us":        "America/New_York",
	"spot_refresh_jp":        "Asia/Tokyo",
	"calendar_refresh":       "America/New_York",
	"calendar_hours_us":      "America/New_York",
	"calendar_hours_jp":      "Asia/Tokyo",
	"underlying_resolve":     "America/New_York",
	"underlying_resolve_jp":  "Asia/Tokyo",
	"iv_history":             "America/New_York",
	"iv_history_jp":          "Asia/Tokyo",
	"option_list_preopen":    "America/New_York",
	"option_list_zone":       "America/New_York",
	"option_list_preopen_jp": "Asia/Tokyo",
}

func idsOfKind(kind string) []string {
	var ids []string
	for _, r := range jobTable {
		if r.Kind == kind {
			ids = append(ids, r.ID)
		}
	}
	slices.Sort(ids)
	return ids
}

func TestTableIsTheWiredJobSet(t *testing.T) {
	t.Parallel()
	// The registered families plus the three jobs the wiring adds outside the registry.
	want := append(familyIDs(), "position_marks", "position_marks_jp", "bars_refresh", "bars_refresh_jp", "fx_refresh", "fx_intraday")
	var got []string
	seen := map[string]bool{}
	for _, r := range jobTable {
		if seen[r.ID] {
			t.Fatalf("%s twice", r.ID)
		}
		seen[r.ID] = true
		got = append(got, r.ID)
	}
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) || len(got) != 49 {
		t.Fatalf("table %v\nwired %v", got, want)
	}
}

func TestForceYesAreFredFundamentalsComputeCandidatesBookRiskEarningsDividendOptionEodThreeCalendarFxBarsMacro(t *testing.T) {
	t.Parallel()
	var yes []string
	for _, r := range jobTable {
		if r.Force {
			yes = append(yes, r.ID)
		}
	}
	if !slices.Equal(yes, []string{"fred_series", "fundamentals", "compute_figures", "compute_figures_jp", "option_candidates", "book_risk", "book_risk_jp",
		"earnings_refresh", "earnings_refresh_jp",
		"dividend_capture", "dividend_capture_jp", "option_eod", "option_eod_jp", "option_eod_index", "option_candidates_jp",
		"calendar_refresh", "fx_refresh", "fx_intraday", "bars_refresh", "bars_refresh_jp", "macro_events", "recon_bars", "recon_bars_jp",
		"data_check", "data_check_jp"}) {
		t.Fatalf("force yes: %v", yes)
	}
}

func TestEveryForceNoJobHasReason(t *testing.T) {
	t.Parallel()
	codes := []string{"moment_mix", "append_only", "attempt_rows", "not_proved", "insert_only"}
	n := 0
	for _, r := range jobTable {
		if !r.runnable() || r.Force {
			if r.ForceReason != "" || r.ForceText != "" {
				t.Errorf("%s carries a force reason it needs not", r.ID)
			}
			continue
		}
		n++
		if !slices.Contains(codes, r.ForceReason) || r.ForceText == "" {
			t.Errorf("%s: reason %q text %q", r.ID, r.ForceReason, r.ForceText)
		}
	}
	if n != 16 {
		t.Fatalf("%d force-no jobs, want 16", n)
	}
}

func TestOptionEodRowsForce(t *testing.T) {
	t.Parallel()
	byID := map[string]jobRow{}
	for _, r := range jobTable {
		byID[r.ID] = r
	}
	for _, id := range []string{"option_eod", "option_eod_jp", "option_eod_index", "option_candidates_jp"} {
		r := byID[id]
		if !r.runnable() || r.Kind != kindTodayOnly || !r.Force {
			t.Errorf("%s: runnable %v kind %v force %v", id, r.runnable(), r.Kind, r.Force)
		}
		if r.ForceReason != "" || r.ForceText != "" {
			t.Errorf("%s carries a force reason it needs not: %q %q", id, r.ForceReason, r.ForceText)
		}
	}
	q := byID["quote_snapshot"]
	if !q.runnable() || q.Force || q.ForceReason != "moment_mix" || q.ForceText == "" {
		t.Errorf("quote_snapshot: %+v", q)
	}
}

func TestZoneOfEachTodayOnlyJobIsTheJobsOwn(t *testing.T) {
	t.Parallel()
	got := map[string]string{}
	for _, r := range jobTable {
		if r.Kind == kindTodayOnly {
			got[r.ID] = r.Zone
		}
	}
	if !maps.Equal(got, wantFourteen) {
		t.Fatalf("table zones %v, want %v", got, wantFourteen)
	}
	for id, z := range wantFourteen {
		if _, err := time.LoadLocation(z); err != nil {
			t.Errorf("%s: zone %s: %v", id, z, err)
		}
	}
}

func TestAnyDayListsMacroEvents(t *testing.T) {
	t.Parallel()
	want := []string{"bars_refresh", "bars_refresh_jp", "book_risk", "book_risk_jp", "compute_figures", "compute_figures_jp",
		"data_check", "data_check_jp", "dividend_capture", "dividend_capture_jp",
		"earnings_refresh", "earnings_refresh_jp", "fred_series", "fundamentals",
		"fx_refresh", "macro_events", "option_candidates", "recon_bars", "recon_bars_jp", "statement_capture"}
	if got := idsOfKind(kindAnyDay); !slices.Equal(got, want) {
		t.Fatalf("any_day %v", got)
	}
	for _, r := range jobTable {
		if r.Kind == kindAnyDay && r.Zone != "" {
			t.Errorf("%s: an any-day job holds no zone", r.ID)
		}
	}
}

func TestTodayOnlyIsExactlyTheFourteenZoned(t *testing.T) {
	t.Parallel()
	want := slices.Sorted(maps.Keys(wantFourteen))
	if got := idsOfKind(kindTodayOnly); !slices.Equal(got, want) {
		t.Fatalf("today_only %v", got)
	}
}

func TestListedOnlyIsExactlyTheEight(t *testing.T) {
	t.Parallel()
	want := []string{"option_ledger", "option_open", "option_open_jp", "option_open_plan", "option_open_plan_jp",
		"option_open_resolve", "option_open_resolve_gap", "option_open_resolve_jp"}
	if got := idsOfKind(kindListedOnly); !slices.Equal(got, want) {
		t.Fatalf("listed_only %v", got)
	}
	if r, _ := jobRowOf("option_ledger"); r.Reason != "caches_failures" {
		t.Fatalf("option_ledger reason %q", r.Reason)
	}
}

func TestEveryListedOnlyJobHasReasonAndSentence(t *testing.T) {
	t.Parallel()
	codes := []string{"no_lower_time_bound", "no_day_guard", "heavy_and_shares_cap", "caches_failures"}
	for _, r := range jobTable {
		if r.Kind != kindListedOnly {
			continue
		}
		if !slices.Contains(codes, r.Reason) || r.Text == "" || r.Needs == "" || r.runnable() {
			t.Errorf("%s: %+v", r.ID, r)
		}
	}
	if r, _ := jobRowOf("quote_snapshot"); r.Note == "" {
		t.Error("quote_snapshot has no note")
	}
}

func TestOnlyOptionEodJpIsInTheTokyoZone(t *testing.T) {
	t.Parallel()
	var tokyo []string
	for _, r := range jobTable {
		if r.Zone == "Asia/Tokyo" {
			tokyo = append(tokyo, r.ID)
		}
	}
	want := []string{"position_marks_jp", "option_eod_jp", "option_candidates_jp", "calendar_hours_jp", "underlying_resolve_jp",
		"iv_history_jp", "option_list_preopen_jp", "spot_refresh_jp"}
	if !slices.Equal(tokyo, want) {
		t.Fatalf("Tokyo jobs %v", tokyo)
	}
}

func TestFxRefreshRunValidatesPastDayWithForce(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 13, 15, 0, 0, 0, time.UTC)
	post := func(job, day, force string) (jobRun, bool) {
		r := &http.Request{PostForm: url.Values{"job": {job}, "day": {day}, "force": {force}}}
		return readJobRun(r, now)
	}
	run, ok := post("fx_refresh", "2026-11-10", "on")
	if !ok || !run.force || run.day != "2026-11-10" || run.job.ID != "fx_refresh" {
		t.Fatalf("past day with force: %+v %v", run, ok)
	}
	if _, ok := post("fx_refresh", "2026-11-14", "on"); ok {
		t.Error("a day after today was accepted")
	}
	if _, ok := post("account_capture", "2026-11-13", "on"); ok {
		t.Error("force on a force-no job was accepted")
	}
}

func TestBarsRefreshRunValidatesPastDayWithForce(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 13, 15, 0, 0, 0, time.UTC)
	post := func(day string) (jobRun, bool) {
		r := &http.Request{PostForm: url.Values{"job": {"bars_refresh"}, "day": {day}, "force": {"on"}}}
		return readJobRun(r, now)
	}
	run, ok := post("2026-11-10")
	if !ok || !run.force || run.day != "2026-11-10" || run.job.ID != "bars_refresh" {
		t.Fatalf("past day with force: %+v %v", run, ok)
	}
	if _, ok := post("2026-11-14"); ok {
		t.Error("a day after today was accepted")
	}
}

func TestEarningsRefreshRunValidatesPastDayWithForce(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 13, 15, 0, 0, 0, time.UTC)
	post := func(day string) (jobRun, bool) {
		r := &http.Request{PostForm: url.Values{"job": {"earnings_refresh"}, "day": {day}, "force": {"on"}}}
		return readJobRun(r, now)
	}
	run, ok := post("2026-11-10")
	if !ok || !run.force || run.day != "2026-11-10" || run.job.ID != "earnings_refresh" {
		t.Fatalf("past day with force: %+v %v", run, ok)
	}
	if _, ok := post("2026-11-14"); ok {
		t.Error("a day after today was accepted")
	}
}

func TestOptionCandidatesAcceptsForcePost(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 13, 15, 0, 0, 0, time.UTC)
	post := func(job, day string) (jobRun, bool) {
		r := &http.Request{PostForm: url.Values{"job": {job}, "day": {day}, "force": {"on"}}}
		return readJobRun(r, now)
	}
	run, ok := post("option_candidates", "2026-11-10")
	if !ok || !run.force || run.day != "2026-11-10" || run.job.ID != "option_candidates" {
		t.Fatalf("past day with force: %+v %v", run, ok)
	}
	if _, ok := post("account_capture", "2026-11-13"); ok {
		t.Error("force on a force-no job was accepted")
	}
}

func TestReconBarsRowIsAnyDay(t *testing.T) {
	t.Parallel()
	r, ok := jobRowOf("recon_bars")
	if !ok || r.Kind != kindAnyDay || !r.Force || r.Zone != "" {
		t.Fatalf("row %+v found %v", r, ok)
	}
}

// TestJobTableNotesAreChineseWithEnglish: every note of the table reads Chinese first with the English
// glossed in parentheses, within the schema limits, and every force-no and listed-only row has its text.
func TestJobTableNotesAreChineseWithEnglish(t *testing.T) {
	t.Parallel()
	gloss := regexp.MustCompile(`\([A-Za-z]`)
	check := func(id, field, text string, limit int) {
		if text == "" {
			return
		}
		if !slices.ContainsFunc([]rune(text), func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
			t.Errorf("%s %s has no Chinese character: %q", id, field, text)
		}
		if !gloss.MatchString(text) {
			t.Errorf("%s %s has no English gloss in parentheses: %q", id, field, text)
		}
		if n := utf8.RuneCountInString(text); n > limit {
			t.Errorf("%s %s is %d runes, limit %d", id, field, n, limit)
		}
	}
	for _, r := range jobTable {
		check(r.ID, "ForceText", r.ForceText, 600)
		check(r.ID, "Text", r.Text, 600)
		check(r.ID, "Needs", r.Needs, 600)
		check(r.ID, "Note", r.Note, 1000)
		if r.runnable() && !r.Force && (r.ForceReason == "" || r.ForceText == "") {
			t.Errorf("%s is force-no without reason or text", r.ID)
		}
		if r.Kind == kindListedOnly && (r.Reason == "" || r.Text == "" || r.Needs == "") {
			t.Errorf("%s is listed only without reason, text or needs", r.ID)
		}
	}
}
