package reconcile

import (
	"context"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store"
)

// liveScript is a scriptJob that reads live quotes: the runner asks it until when a key can still be filled.
type liveScript struct {
	*scriptJob
	until time.Time
}

func (j liveScript) LiveUntil(string, string) (time.Time, bool) { return j.until, true }

// liveFake is a fakeJob with a live cut-off per subject key; a subject not listed has none.
type liveFake struct {
	*fakeJob
	until map[string]time.Time
}

func (j liveFake) LiveUntil(_, subject string) (time.Time, bool) {
	at, ok := j.until[subject]
	return at, ok
}

func lateLiveRun(t *testing.T) (*fakeLedger, *scriptJob) {
	t.Helper()
	// 16:00Z is after the stop of the job (15:00Z) and before the window close of the dataset (21:00Z).
	clk := clockwork.NewFakeClockAt(utc("2026-11-04T16:00:00Z"))
	led := newLedger()
	led.cursor = store.Cursor{Day: "2026-11-03"}
	sj := &scriptJob{keys: []contracts.ExpectedKey{keyA}, fn: func(contracts.Day, int) contracts.JobResult {
		// What the job of 2026-12-09 ended with on frozen quotes: a fault, not a data fact.
		return contracts.JobResult{Returned: 66, Err: kindErr{kind: contracts.Permanent}}
	}}
	job := liveScript{scriptJob: sj, until: utc("2026-11-04T15:00:00Z")}
	rec := NewWithRule(led, oneDay(), clk, []contracts.Job{job}, runner.WindowRule{CalendarID: "XNYS"})
	if err := rec.Reconcile(context.Background(), "2026-11-04"); err != nil {
		t.Fatal(err)
	}
	return led, sj
}

func TestWindowPassedNotExecuted(t *testing.T) {
	// covers: A1
	t.Parallel()
	led, job := lateLiveRun(t)
	if job.calls() != 0 {
		t.Fatalf("the job ran %d times after its window passed, want 0", job.calls())
	}
	if led.present["2026-11-04"][keyA] != store.StatusNoValue {
		t.Fatalf("key mark = %q, want no_value", led.present["2026-11-04"][keyA])
	}
}

func TestWindowPassedCoverageRow(t *testing.T) {
	// covers: A2
	t.Parallel()
	led, _ := lateLiveRun(t)
	runs := led.runs["2026-11-04"]
	if len(runs) != 1 {
		t.Fatalf("runs = %+v, want one row", runs)
	}
	got := runs[0]
	if got.ReasonCode != "window_passed" || got.Status != store.RunDone || got.ErrorCode != "" {
		t.Fatalf("row = %+v, want done, reason window_passed, no error code", got)
	}
}

func TestUnfillableNoFaultAlert(t *testing.T) {
	// covers: A4
	t.Parallel()
	led, _ := lateLiveRun(t)
	for _, r := range led.runs["2026-11-04"] {
		if r.ErrorCode != "" {
			t.Fatalf("run %+v carries error code %q: the task-fault alert reads it", r, r.ErrorCode)
		}
	}
}

func TestUnfillableNotCountedInBackfillBrake(t *testing.T) {
	// covers: A7
	t.Parallel()
	keys := unKeys("ds", 5)
	l := bfSetup(bfDay, keys...)
	results := map[contracts.ExpectedKey]contracts.JobResult{}
	for _, k := range keys {
		results[k] = unRetry
	}
	job := liveFake{
		fakeJob: &fakeJob{keys: keys, results: results},
		until:   map[string]time.Time{"s2": utc("2026-11-04T15:00:00Z")},
	}
	res, err := forceRec(l, afterClose(), job).BackfillWith(context.Background(), bfDay, nil, runner.BackfillOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if line := lineOf(t, res, keys[2]); line.Group != "unfillable" || line.ReasonCode != "window_passed" {
		t.Fatalf("key 2 line %+v, want unfillable window_passed", line)
	}
	if line := lineOf(t, res, keys[3]); line.Group != runner.GroupRan {
		t.Fatalf("key 3 line %+v, want ran: the unfillable key must not count", line)
	}
	if line := lineOf(t, res, keys[4]); line.Group != runner.GroupNotReached || line.ReasonCode != "broker_silent" {
		t.Fatalf("key 4 line %+v, want broker_silent after three retryable keys", line)
	}
}
