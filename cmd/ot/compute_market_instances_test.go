package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/sched"
)

// The compute and check jobs run once per market (market_instances.go): compute_figures, position_marks, book_risk
// and data_check.
var perMarketComputeBases = []string{"compute_figures", "position_marks", "book_risk", "data_check"}

// scheduledStub is a job that holds the slot of an instance and nothing else.
type scheduledStub struct {
	contracts.Job
	id     string
	cal    string
	offset time.Duration
}

func (s scheduledStub) ID() string { return s.id }
func (s scheduledStub) Rules() runner.JobRules {
	return runner.JobRules{Scheduled: true, Calendar: s.cal, Anchor: "session_close", Offset: s.offset}
}

// computeInstances is one stub per instance of the four jobs, each on the slot the declaration gives it.
func computeInstances() []contracts.Job {
	var out []contracts.Job
	for _, base := range perMarketComputeBases {
		for _, m := range marketsOf(base) {
			out = append(out, scheduledStub{id: m.ID, cal: m.Calendar, offset: m.Offset})
		}
	}
	return out
}

// covers: A1
func TestComputeAndMarksPerMarket(t *testing.T) {
	t.Parallel()
	for _, base := range perMarketComputeBases {
		ms := marketsOf(base)
		if len(ms) != 2 || ms[0].ID != base || ms[0].Calendar != "XNYS" || ms[1].ID != base+"_jp" ||
			ms[1].Calendar != "XTKS" || ms[1].Zone != "Asia/Tokyo" {
			t.Errorf("%s instances %+v, want %s on XNYS and %s_jp on XTKS in Tokyo", base, ms, base, base)
			continue
		}
		if !ms[0].Rest || ms[1].Rest {
			t.Errorf("%s: the US instance must take the rest and the Tokyo one must not: %+v", base, ms)
		}
		if _, ok := jobRowOf(base + "_jp"); !ok {
			t.Errorf("the job console lacks %s_jp", base)
		}
	}
	for _, id := range []string{"compute_figures_jp", "book_risk_jp", "data_check_jp"} {
		if !slices.Contains(familyIDs(), id) {
			t.Errorf("%s is no registered family", id)
		}
	}
}

// covers: A4
func TestNoComputeForClosedMarket(t *testing.T) {
	t.Parallel()
	startsOn := func(cal closedOn, day time.Time) []string {
		starts, err := sched.NextStarts(t.Context(), cal, slotsOf(t, computeInstances()), day, 1)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, s := range starts {
			ids = append(ids, s.JobID)
		}
		slices.Sort(ids)
		return ids
	}
	us := []string{"book_risk", "compute_figures", "data_check", "position_marks"}
	jp := []string{"book_risk_jp", "compute_figures_jp", "data_check_jp", "position_marks_jp"}
	// Monday 2026-11-23: Labour Thanksgiving Day, Tokyo is closed.
	if got := startsOn(closedOn{cgMarketSessions{}, "XTKS", "2026-11-23"}, time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC)); !slices.Equal(got, us) {
		t.Errorf("starts on the Tokyo holiday %v, want only %v", got, us)
	}
	// Thursday 2026-11-26: Thanksgiving, New York is closed.
	if got := startsOn(closedOn{cgMarketSessions{}, "XNYS", "2026-11-26"}, time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)); !slices.Equal(got, jp) {
		t.Errorf("starts on the New York holiday %v, want only %v", got, jp)
	}
}

// covers: A5
func TestMarketComputeJobsWiredWithAfter(t *testing.T) {
	t.Parallel()
	known := map[string]bool{}
	for _, r := range jobTable {
		known[r.ID] = true
	}
	// the upstream jobs an instance really has: its market's entry, else the declaration of its job
	after := map[string][]string{}
	for _, j := range marketRuleJobs(t) {
		after[j.ID()] = runner.RulesOf(j).After
	}
	for _, base := range perMarketComputeBases {
		for _, m := range marketsOf(base) {
			jp := strings.HasSuffix(m.ID, "_jp")
			if len(after[m.ID]) == 0 && m.ID != "position_marks_jp" {
				t.Errorf("%s declares no upstream", m.ID)
			}
			for _, up := range after[m.ID] {
				if !known[up] {
					t.Errorf("%s follows %s, which is no job", m.ID, up)
				}
				if jp != strings.HasSuffix(up, "_jp") {
					t.Errorf("%s follows %s, a job of the other market", m.ID, up)
				}
			}
		}
	}
	// The data health page lists the Tokyo instances on their calendar.
	health := dataHealthJobs()
	for _, id := range []string{"compute_figures_jp", "position_marks_jp", "book_risk_jp"} {
		if j := dataHealthJobOf(t, health, id); j.Calendar != "XTKS" {
			t.Errorf("data health %s calendar %q, want XTKS", id, j.Calendar)
		}
	}
}
