package sched

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
)

// ruledRules are the rules of the job that answers Rules() and none of the single-purpose methods.
func ruledRules() runner.JobRules {
	return runner.JobRules{
		Scheduled: true, Calendar: "XNYS", Anchor: "session_close", Offset: 20 * time.Minute,
		Every: 10 * time.Minute, Span: time.Hour,
		Window: &runner.WindowRule{CalendarID: "XNYS", CloseOffset: 3 * time.Hour}, RestartSensitive: true,
	}
}

type plainJob struct{ id string }

func (j plainJob) ID() string { return j.id }
func (plainJob) Plan(context.Context, contracts.Day) ([]contracts.ExpectedKey, string, error) {
	return nil, "", nil
}
func (plainJob) Run(context.Context, contracts.Day, []contracts.ExpectedKey) contracts.JobResult {
	return contracts.JobResult{}
}

type rulesJob struct{ plainJob }

func (rulesJob) Rules() runner.JobRules { return ruledRules() }

// covers: A3
func TestTickerSlotsAndWindowFromJobRules(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	job := rulesJob{plainJob{id: "ruled"}}
	h.jobs = []contracts.Job{job}
	tk := New(h.fence, h.led, h.ops, tickerCal(), h.clk, h.rec, nil, h.jobs, nil, h.exe).(*ticker)

	want := []runner.Slot{{JobID: "ruled", CalendarID: "XNYS", Anchor: "session_close", Offset: 20 * time.Minute,
		Every: 10 * time.Minute, Span: time.Hour}}
	if got := tk.slots(); !reflect.DeepEqual(got, want) {
		t.Errorf("slots = %+v, want %+v", got, want)
	}
	at := utc("2025-11-26T21:20:00Z")
	if got, wantEnd := tk.windowEnd(context.Background(), job, "XNYS", at), utc("2025-11-27T00:00:00Z"); !got.Equal(wantEnd) {
		t.Errorf("windowEnd = %v, want %v", got, wantEnd)
	}
	states := tk.states(context.Background(), tickerStart, tk.slots(), nil)
	if len(states) != 1 || !states[0].RestartSensitive {
		t.Errorf("states = %+v, want the job restart sensitive", states)
	}
}
