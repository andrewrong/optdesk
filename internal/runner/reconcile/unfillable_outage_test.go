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

// gatewayDown is a GatewayCheck with a fixed answer.
type gatewayDown bool

func (g gatewayDown) Down(context.Context) bool { return bool(g) }

func outageRec(l store.OpsLedger, clk clockwork.Clock, down bool, jobs ...contracts.Job) *reconciler {
	kr := NewKeyRunner(l, nil, clk)
	WithGatewayCheck(kr, gatewayDown(down))
	return newReconciler(l, nil, oneDay(), clk, jobs, runner.WindowRule{CalendarID: "XNYS"}, kr)
}

func TestOutageUnfillableNotExecuted(t *testing.T) {
	// covers: A3
	t.Parallel()
	for _, tc := range []struct {
		name       string
		down       bool
		wantCalls  int
		wantReason string
	}{
		{"gateway down", true, 0, "outage"},
		{"gateway up", false, 1, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			clk := clockwork.NewFakeClockAt(utc("2026-11-04T15:00:00Z")) // inside the window
			led := newLedger()
			led.cursor = store.Cursor{Day: "2026-11-03"}
			sj := &scriptJob{keys: []contracts.ExpectedKey{keyA}, fn: func(contracts.Day, int) contracts.JobResult {
				return contracts.JobResult{Returned: 1, Usable: 1}
			}}
			job := liveScript{scriptJob: sj, until: utc("2026-11-04T20:00:00Z")}
			if err := outageRec(led, clk, tc.down, job).Reconcile(context.Background(), "2026-11-04"); err != nil {
				t.Fatal(err)
			}
			if sj.calls() != tc.wantCalls {
				t.Fatalf("job ran %d times, want %d", sj.calls(), tc.wantCalls)
			}
			runs := led.runs["2026-11-04"]
			if len(runs) != 1 || runs[0].ReasonCode != tc.wantReason || runs[0].ErrorCode != "" {
				t.Fatalf("runs = %+v, want one row with reason %q and no error code", runs, tc.wantReason)
			}
		})
	}
}

func TestOutageBackfillUnfillable(t *testing.T) {
	// covers: A3
	t.Parallel()
	keys := unKeys("ds", 4)
	l := bfSetup(bfDay, keys...)
	until := map[string]time.Time{}
	for _, k := range keys {
		until[k.SubjectKey] = utc("2026-11-30T00:00:00Z")
	}
	job := liveFake{fakeJob: &fakeJob{keys: keys}, until: until}
	res, err := outageRec(l, afterClose(), true, job).BackfillWith(context.Background(), bfDay, nil, runner.BackfillOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(job.calls) != 0 {
		t.Fatalf("the job ran for %v during an outage", job.calls)
	}
	for _, k := range keys {
		if line := lineOf(t, res, k); line.Group != runner.GroupUnfillable || line.ReasonCode != "outage" {
			t.Fatalf("line %+v, want unfillable outage", line)
		}
	}
}
