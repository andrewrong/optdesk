package main

import (
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/runner"
)

func win(cal string, open, closeOff time.Duration) *runner.WindowRule {
	return &runner.WindowRule{CalendarID: cal, OpenOffset: open, CloseOffset: closeOff}
}

// refOptionRules is the JobRules of every option job of the five packages before they declared them in one place,
// as the runner read them from the per-field methods (job.toml of each job): the table is the reference, written out
// by hand. A constructor variant of a job has the same rules as its base.
var refOptionRules = map[string]runner.JobRules{
	"option_open_plan": {Scheduled: true, Calendar: "XNYS", Anchor: "session_open", Offset: -45 * time.Minute,
		RunBound: 45 * time.Minute, Window: win("XNYS", 0, 0)},
	"option_open_plan_jp": {Scheduled: true, Calendar: "XTKS", Anchor: "session_open", Offset: -45 * time.Minute,
		RunBound: 30 * time.Minute, Window: win("XTKS", 0, 0)},
	"option_open_resolve": {Scheduled: true, Calendar: "XNYS", Anchor: "session_close", Offset: time.Hour,
		RunBound: 10 * time.Minute, Window: win("XNYS", 0, 5*time.Hour)},
	"option_open_resolve_jp": {Scheduled: true, Calendar: "XTKS", Anchor: "session_close", Offset: time.Hour,
		RunBound: 10 * time.Minute, Window: win("XTKS", 0, 5*time.Hour)},
	"option_open_resolve_gap": {Scheduled: true, Calendar: "XNYS", Anchor: "session_open", Offset: -90 * time.Minute,
		RunBound: 10 * time.Minute, Window: win("XNYS", 0, 0)},
	"option_open": {Scheduled: true, Calendar: "XNYS", Anchor: "session_open", Offset: 5 * time.Minute, RunBound: 25 * time.Minute,
		After: []string{"option_open_plan"}, RestartSensitive: true, Window: win("XNYS", 0, 0)},
	"option_open_jp": {Scheduled: true, Calendar: "XTKS", Anchor: "session_open", Offset: 5 * time.Minute, RunBound: 20 * time.Minute,
		After: []string{"option_open_plan_jp"}, RestartSensitive: true, Window: win("XTKS", 0, 0)},
	"option_list_preopen": {Scheduled: true, Calendar: "XNYS", Anchor: "session_open", Zone: "America/New_York",
		Offset: -195 * time.Minute, RunBound: 47 * time.Minute, Window: win("XNYS", 0, 0)},
	"option_list_zone": {Scheduled: true, Calendar: "XNYS", Anchor: "session_open", Zone: "America/New_York",
		Offset: -75 * time.Minute, RunBound: 27 * time.Minute, Window: win("XNYS", 0, 0)},
	"option_list_preopen_jp": {Scheduled: true, Calendar: "XTKS", Anchor: "session_open", Zone: "Asia/Tokyo",
		RunBound: 22 * time.Minute, Window: win("XTKS", 0, 0)},
	"option_eod": {Scheduled: true, Calendar: "XNYS", Anchor: "session_close", Offset: -180 * time.Minute,
		RunBound: 14 * time.Minute, RestartSensitive: true, Window: win("XNYS", 90*time.Minute, 0)},
	"option_eod_jp": {Scheduled: true, Calendar: "XTKS", Anchor: "session_close", Offset: -15 * time.Minute,
		RunBound: 14 * time.Minute, RestartSensitive: true, Window: win("XTKS", 90*time.Minute, 0)},
	"option_eod_index": {Scheduled: true, Calendar: "XNYS", Anchor: "session_close", Offset: -15 * time.Minute,
		RunBound: 14 * time.Minute, RestartSensitive: true, Window: win("XNYS", 90*time.Minute, 0)},
	"option_candidates": {Scheduled: true, Calendar: "XNYS", Anchor: "session_open", Zone: "America/New_York",
		Offset: 5 * time.Minute, RunBound: 10 * time.Minute, After: []string{"option_open"}},
	"option_candidates_jp": {Scheduled: true, Calendar: "XTKS", Anchor: "session_open", Zone: "Asia/Tokyo",
		Offset: 5 * time.Minute, RunBound: 10 * time.Minute, After: []string{"option_open_jp"}},
	"option_ledger": {Scheduled: true, Calendar: "XNYS", Anchor: "session_close", Offset: 780 * time.Minute, RunBound: 30 * time.Minute},
	"quote_snapshot": {Scheduled: true, Calendar: "XNYS", Anchor: "time", Zone: "America/New_York", Offset: 9*time.Hour + 45*time.Minute,
		RunBound: 16 * time.Minute, Every: 15 * time.Minute, Span: 5*time.Hour + 45*time.Minute, Window: win("XNYS", 0, 4*time.Hour)},
}

// baseID is the job id of a built instance name ("option_eod watch" is a constructor variant of option_eod).
func baseID(name string) string { return strings.Fields(name)[0] }

// The rules the runner reads from each option job are the reference table, whatever way the jobs declare them.
func TestOptionJobRulesUnchanged(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for name, j := range optionRuleJobs(t) {
		id := baseID(name)
		if j.ID() != id {
			t.Errorf("%s has the id %s", name, j.ID())
		}
		want, ok := refOptionRules[id]
		if !ok {
			t.Errorf("%s is not in the table", name)
			continue
		}
		seen[id] = true
		if got := runner.RulesOf(j); !sameRules(got, want) {
			t.Errorf("%s rules %+v (window %v), want %+v (window %v)", name, got, got.Window, want, want.Window)
		}
	}
	if len(seen) != len(refOptionRules) {
		t.Errorf("%d jobs built, the table has %d", len(seen), len(refOptionRules))
	}
}

// The option jobs declare their rules in one method, Rules(), and no longer answer the single-purpose ones.
func TestOptionJobsDeclareJobRules(t *testing.T) {
	// covers: A2
	t.Parallel()
	for name, j := range optionRuleJobs(t) {
		if _, ok := j.(runner.Ruled); !ok {
			t.Errorf("%s has no Rules()", name)
		}
		if _, ok := j.(runner.Scheduled); ok {
			t.Errorf("%s still has Schedule()", name)
		}
		if _, ok := j.(runner.Repeated); ok {
			t.Errorf("%s still has Repeat()", name)
		}
		if _, ok := j.(runner.Windowed); ok {
			t.Errorf("%s still has Window()", name)
		}
		if _, ok := j.(runner.Dependent); ok {
			t.Errorf("%s still has After()", name)
		}
		if _, ok := j.(runner.Bounded); ok {
			t.Errorf("%s still has RunBound()", name)
		}
		if _, ok := j.(runner.RestartSensitive); ok {
			t.Errorf("%s still has RestartSensitive()", name)
		}
	}
}
