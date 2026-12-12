package main

import (
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/runner"
)

// refRemainingRules is the JobRules of the jobs of the ten packages before they declared them in one place, as the
// runner read them from the per-field methods (job.toml of each job): the table is the reference, written out by
// hand. A constructor variant of a job has the same rules as its base.
var refRemainingRules = map[string]runner.JobRules{
	"account_capture": {Scheduled: true, Calendar: "XNYS", Anchor: "session_close", Offset: 30 * time.Minute, RunBound: 10 * time.Minute,
		RestartSensitive: true, Window: win("XNYS", 0, 40*time.Minute)},
	"statement_capture": {Scheduled: true, Calendar: "XNYS", Anchor: "session_close", Offset: 14 * time.Hour, RunBound: 10 * time.Minute},
	"calendar_hours_us": {Scheduled: true, Calendar: "XNYS", Anchor: "session_open", Zone: "America/New_York", Offset: -20 * time.Minute,
		RunBound: 5 * time.Minute},
	"calendar_hours_jp": {Scheduled: true, Calendar: "XTKS", Anchor: "session_open", Zone: "Asia/Tokyo", Offset: -20 * time.Minute,
		RunBound: 5 * time.Minute},
	"calendar_refresh": {Scheduled: true, Calendar: "XNYS", Anchor: "session_open", Zone: "America/New_York", Offset: -30 * time.Minute,
		RunBound: 5 * time.Minute},
	"fred_series": {Scheduled: true, Calendar: "XNYS", Anchor: "time", Zone: "America/New_York", Offset: 7*time.Hour + 30*time.Minute,
		RunBound: 5 * time.Minute, Window: win("XNYS", 0, 96*time.Hour)},
	"fundamentals": {Scheduled: true, Calendar: "XNYS", Anchor: "time", Zone: "America/New_York", Offset: 8 * time.Hour,
		RunBound: 10 * time.Minute, Window: win("XNYS", 0, 96*time.Hour)},
	"fx_refresh": {Scheduled: true, Calendar: "XNYS", Anchor: "session_close", Offset: 15 * time.Minute, RunBound: 10 * time.Minute},
	"fx_intraday": {Scheduled: true, Calendar: "XNYS", Anchor: "time", Zone: "America/New_York", Offset: 9*time.Hour + 30*time.Minute,
		RunBound: 5 * time.Minute, Every: 30 * time.Minute, Span: 6 * time.Hour},
	"macro_events": {Scheduled: true, Calendar: "XNYS", Anchor: "time", Zone: "America/New_York", Offset: 6 * time.Hour, RunBound: 5 * time.Minute},
	"spot_refresh_us": {Scheduled: true, Calendar: "XNYS", Anchor: "session_open", RunBound: 55 * time.Second,
		Every: time.Minute, Span: 6*time.Hour + 31*time.Minute},
	"spot_refresh_jp": {Scheduled: true, Calendar: "XTKS", Anchor: "session_open", RunBound: 55 * time.Second,
		Every: time.Minute, Span: 6*time.Hour + 31*time.Minute},
}

// The rules the runner reads from each of these jobs are the reference table, whatever way the jobs declare them.
func TestRemainingJobRulesUnchanged(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for name, j := range remainingRuleJobs(t) {
		want, ok := refRemainingRules[j.ID()]
		if !ok {
			t.Errorf("%s is not in the table", name)
			continue
		}
		seen[j.ID()] = true
		if got := runner.RulesOf(j); !sameRules(got, want) {
			t.Errorf("%s rules %+v (window %v), want %+v (window %v)", name, got, got.Window, want, want.Window)
		}
	}
	if len(seen) != len(refRemainingRules) {
		t.Errorf("%d jobs built, the table has %d", len(seen), len(refRemainingRules))
	}
}

// Every scheduled production job declares its rules in one method, Rules(), and none answers a single-purpose one.
func TestAllProductionJobsDeclareJobRules(t *testing.T) {
	// covers: A2
	t.Parallel()
	for id, j := range productionRuleJobs(t) {
		if _, ok := j.(runner.Ruled); !ok {
			t.Errorf("%s has no Rules()", id)
		}
		if _, ok := j.(runner.Scheduled); ok {
			t.Errorf("%s still has Schedule()", id)
		}
		if _, ok := j.(runner.Repeated); ok {
			t.Errorf("%s still has Repeat()", id)
		}
		if _, ok := j.(runner.Windowed); ok {
			t.Errorf("%s still has Window()", id)
		}
		if _, ok := j.(runner.Dependent); ok {
			t.Errorf("%s still has After()", id)
		}
		if _, ok := j.(runner.Bounded); ok {
			t.Errorf("%s still has RunBound()", id)
		}
		if _, ok := j.(runner.RestartSensitive); ok {
			t.Errorf("%s still has RestartSensitive()", id)
		}
	}
}
