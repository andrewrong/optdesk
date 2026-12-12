package main

import (
	"slices"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/runner"
)

// refRules is the JobRules of every market instance before the jobs declared them in one place, read through
// runner.RulesOf from the per-field methods: the table is the reference, written out by hand.
var refRules = map[string]runner.JobRules{
	"bars_refresh":    {Scheduled: true, Calendar: "XNYS", Anchor: "session_close", Offset: 10 * time.Minute, RunBound: 10 * time.Minute},
	"bars_refresh_jp": {Scheduled: true, Calendar: "XTKS", Anchor: "session_close", Offset: 10 * time.Minute, RunBound: 10 * time.Minute},
	"recon_bars":      {Scheduled: true, Calendar: "XNYS", Anchor: "session_close", Offset: 30 * time.Minute, RunBound: 30 * time.Minute},
	"recon_bars_jp":   {Scheduled: true, Calendar: "XTKS", Anchor: "session_close", Offset: 30 * time.Minute, RunBound: 30 * time.Minute},
	"iv_history":      {Scheduled: true, Calendar: "XNYS", Anchor: "session_close", Offset: 10 * time.Minute, RunBound: 10 * time.Minute},
	"iv_history_jp":   {Scheduled: true, Calendar: "XTKS", Anchor: "session_close", Offset: 10 * time.Minute, RunBound: 10 * time.Minute},
	"underlying_resolve": {Scheduled: true, Calendar: "XNYS", Anchor: "session_close", Zone: "America/New_York",
		Offset: 45 * time.Minute, RunBound: 10 * time.Minute},
	"underlying_resolve_jp": {Scheduled: true, Calendar: "XTKS", Anchor: "session_close", Zone: "Asia/Tokyo",
		Offset: 45 * time.Minute, RunBound: 10 * time.Minute},
	"earnings_refresh": {Scheduled: true, Calendar: "XNYS", Anchor: "session_close", Zone: "America/New_York",
		Offset: 30 * time.Minute, RunBound: 10 * time.Minute},
	"earnings_refresh_jp": {Scheduled: true, Calendar: "XTKS", Anchor: "session_close", Zone: "Asia/Tokyo",
		Offset: 30 * time.Minute, RunBound: 10 * time.Minute},
	"dividend_capture": {Scheduled: true, Calendar: "XNYS", Anchor: "session_close", Zone: "America/New_York",
		Offset: 30 * time.Minute, RunBound: 10 * time.Minute},
	"dividend_capture_jp": {Scheduled: true, Calendar: "XTKS", Anchor: "session_close", Zone: "Asia/Tokyo",
		Offset: 30 * time.Minute, RunBound: 10 * time.Minute},
	"compute_figures": {Scheduled: true, Calendar: "XNYS", Anchor: "session_close", Offset: 20 * time.Minute,
		RunBound: 10 * time.Minute, After: []string{"iv_history", "option_eod", "quote_snapshot"}},
	"compute_figures_jp": {Scheduled: true, Calendar: "XTKS", Anchor: "session_close", Offset: 20 * time.Minute,
		RunBound: 10 * time.Minute, After: []string{"iv_history_jp", "option_eod_jp"}},
	"position_marks": {Scheduled: true, Calendar: "XNYS", Anchor: "session_close", Offset: 40 * time.Minute, RunBound: 10 * time.Minute,
		After: []string{"account_capture"}, RestartSensitive: true, Window: &runner.WindowRule{CalendarID: "XNYS", CloseOffset: 50 * time.Minute}},
	"position_marks_jp": {Scheduled: true, Calendar: "XTKS", Anchor: "session_close", Offset: 40 * time.Minute, RunBound: 10 * time.Minute,
		RestartSensitive: true, Window: &runner.WindowRule{CalendarID: "XTKS", CloseOffset: 50 * time.Minute}},
	"book_risk": {Scheduled: true, Calendar: "XNYS", Anchor: "session_close", Zone: "America/New_York", Offset: 45 * time.Minute,
		RunBound: 10 * time.Minute, After: []string{"option_candidates", "position_marks"}},
	"book_risk_jp": {Scheduled: true, Calendar: "XTKS", Anchor: "session_close", Zone: "America/New_York", Offset: 45 * time.Minute,
		RunBound: 10 * time.Minute, After: []string{"option_candidates_jp", "position_marks_jp"}},
	"data_check": {Scheduled: true, Calendar: "XNYS", Anchor: "session_close", Zone: "America/New_York", Offset: 120 * time.Minute,
		RunBound: 10 * time.Minute, After: []string{"book_risk", "recon_bars"}},
	"data_check_jp": {Scheduled: true, Calendar: "XTKS", Anchor: "session_close", Zone: "America/New_York", Offset: 120 * time.Minute,
		RunBound: 10 * time.Minute, After: []string{"book_risk_jp", "recon_bars_jp"}},
}

func sameWindow(a, b *runner.WindowRule) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// sameRules compares two JobRules field by field; a nil and an empty After are the same.
func sameRules(a, b runner.JobRules) bool {
	return a.Scheduled == b.Scheduled && a.Calendar == b.Calendar && a.Anchor == b.Anchor && a.Zone == b.Zone &&
		a.Offset == b.Offset && sameWindow(a.Window, b.Window) && slices.Equal(a.After, b.After) &&
		a.Every == b.Every && a.Span == b.Span && a.RunBound == b.RunBound && a.RestartSensitive == b.RestartSensitive
}

// The rules the runner reads from each market instance are the reference table, whatever way the jobs declare them.
func TestMarketJobRulesUnchanged(t *testing.T) {
	t.Parallel()
	got := map[string]runner.JobRules{}
	for _, j := range marketRuleJobs(t) {
		got[j.ID()] = runner.RulesOf(j)
	}
	for id, want := range refRules {
		g, ok := got[id]
		if !ok {
			t.Errorf("%s is not built", id)
			continue
		}
		if !sameRules(g, want) {
			t.Errorf("%s rules %+v, want %+v", id, g, want)
		}
	}
	if len(got) != len(refRules) {
		t.Errorf("%d instances built, the table has %d", len(got), len(refRules))
	}
}

// Each instance takes calendar and offset from its market declaration; a job that declares a zone has one on every
// instance, and nothing else of the base job's rules changes with the market.
func TestMarketInstanceRulesMatchDeclaration(t *testing.T) {
	t.Parallel()
	byID := map[string]runner.JobRules{}
	for _, j := range marketRuleJobs(t) {
		byID[j.ID()] = runner.RulesOf(j)
	}
	for base, decls := range marketJobs {
		first := byID[base]
		for _, d := range decls {
			id := base + d.suffix
			got, ok := byID[id]
			if !ok {
				t.Errorf("%s is not built", id)
				continue
			}
			if got.Calendar != d.calendar || got.Offset != d.offset {
				t.Errorf("%s: calendar %s offset %v, declared %s %v", id, got.Calendar, got.Offset, d.calendar, d.offset)
			}
			if (got.Zone == "") != (first.Zone == "") || got.Anchor != first.Anchor || got.RunBound != first.RunBound ||
				got.RestartSensitive != first.RestartSensitive {
				t.Errorf("%s: %+v differs from its base job %+v beyond calendar, offset and upstream", id, got, first)
			}
		}
	}
}

// The ten jobs declare their rules in one method, Rules(), and no longer answer the single-purpose ones.
func TestMarketJobsDeclareJobRules(t *testing.T) {
	// covers: A3
	t.Parallel()
	for _, j := range marketRuleJobs(t) {
		if _, ok := j.(runner.Ruled); !ok {
			t.Errorf("%s has no Rules()", j.ID())
		}
		if _, ok := j.(runner.Scheduled); ok {
			t.Errorf("%s still has Schedule()", j.ID())
		}
		if _, ok := j.(runner.Repeated); ok {
			t.Errorf("%s still has Repeat()", j.ID())
		}
		if _, ok := j.(runner.Windowed); ok {
			t.Errorf("%s still has Window()", j.ID())
		}
		if _, ok := j.(runner.Dependent); ok {
			t.Errorf("%s still has After()", j.ID())
		}
		if _, ok := j.(runner.Bounded); ok {
			t.Errorf("%s still has RunBound()", j.ID())
		}
		if _, ok := j.(runner.RestartSensitive); ok {
			t.Errorf("%s still has RestartSensitive()", j.ID())
		}
	}
}

// marketAfter keeps only the upstream jobs an instance cannot take from the declaration of its job: an entry
// that says what the job already declares as its own is a second copy.
func TestMarketAfterHoldsOnlyWhatJobsDoNotDeclare(t *testing.T) {
	// covers: A2
	t.Parallel()
	bare := map[string][]string{}
	for _, j := range marketRuleJobsWith(t, func(m *shared.Market) { m.After = nil }) {
		bare[j.ID()] = runner.RulesOf(j).After
	}
	for id, after := range marketAfter {
		if slices.Equal(after, bare[id]) {
			t.Errorf("marketAfter[%s] = %v is what the job declares without it", id, after)
		}
	}
}
