package reconcile

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store"
)

// inputJob is a fakeJob that declares, per key, the keys it reads (the Inputs method of a job whose job.toml lists inputs).
type inputJob struct {
	*fakeJob
	in map[contracts.ExpectedKey][]contracts.ExpectedKey
}

func (j inputJob) Inputs(k contracts.ExpectedKey) []contracts.ExpectedKey { return j.in[k] }

func upKey(n int) contracts.ExpectedKey {
	return contracts.ExpectedKey{DatasetID: "up", SubjectKey: fmt.Sprintf("s%d", n)}
}

// inputWorld is a ledger of bfDay with upstream keys up|s0..up|s(n-1) and downstream keys down|s0..; downstream key i reads upstream key i.
func inputWorld(n int) (*spyLedger, []contracts.ExpectedKey, map[contracts.ExpectedKey][]contracts.ExpectedKey) {
	down := unKeys("down", n)
	in := map[contracts.ExpectedKey][]contracts.ExpectedKey{}
	var all []contracts.ExpectedKey
	for i, k := range down {
		in[k] = []contracts.ExpectedKey{upKey(i)}
		all = append(all, upKey(i), k)
	}
	return bfSetup(bfDay, all...), down, in
}

// unfillableUp marks up|s<i> no_value with a clean run that ended with reason.
func unfillableUp(l *spyLedger, i int, reason string) {
	k := upKey(i)
	l.present[bfDay] = map[contracts.ExpectedKey]store.PresentStatus{k: store.StatusNoValue}
	l.runs[bfDay] = append(l.runs[bfDay], store.Run{
		ID: runID(bfDay, k, 1), Day: bfDay, Key: k, Status: store.RunDone, ReasonCode: reason, FinishedAt: utc("2026-11-05T00:00:00Z"),
	})
}

func runDown(t *testing.T, l store.OpsLedger, job contracts.Job, k contracts.ExpectedKey) store.Run {
	t.Helper()
	rec, err := NewKeyRunner(l, nil, afterClose()).RunKey(context.Background(), job, bfDay, k, 1, afterClose().Now(), afterClose().Now(), "backfill")
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func TestInputKeysCheckedBeforeRun(t *testing.T) {
	// covers: A1
	t.Parallel()
	l, down, in := inputWorld(1)
	job := inputJob{&fakeJob{keys: down}, in}
	runDown(t, l, job, down[0]) // the upstream key is not marked
	if len(job.calls) != 0 {
		t.Fatalf("the job ran %d times with its input key not marked, want 0", len(job.calls))
	}
}

func TestInputUnfillableInherited(t *testing.T) {
	// covers: A2
	t.Parallel()
	for _, why := range []string{"window_passed", "outage", "input_unfillable:deep"} {
		l, down, in := inputWorld(1)
		unfillableUp(l, 0, why)
		job := inputJob{&fakeJob{keys: down}, in}
		rec := runDown(t, l, job, down[0])
		if len(job.calls) != 0 {
			t.Fatalf("%s: the job ran", why)
		}
		if rec.ReasonCode != "input_unfillable:up" || l.present[bfDay][down[0]] != store.StatusNoValue {
			t.Fatalf("%s: rec %+v mark %q, want reason input_unfillable:up and no_value", why, rec, l.present[bfDay][down[0]])
		}
	}
}

func TestInheritedUnfillableCoverageRow(t *testing.T) {
	// covers: A3
	t.Parallel()
	l, down, in := inputWorld(1)
	unfillableUp(l, 0, "window_passed")
	runDown(t, l, inputJob{&fakeJob{keys: down}, in}, down[0])
	var row store.Run
	for _, r := range l.runs[bfDay] {
		if r.Key == down[0] {
			row = r
		}
	}
	if row.ReasonCode != "input_unfillable:up" || row.Status != store.RunDone || row.ErrorCode != "" {
		t.Fatalf("row = %+v, want a done row with reason input_unfillable:up and no error code", row)
	}
}

func TestInheritedUnfillableNoRetryNoAlert(t *testing.T) {
	// covers: A3
	t.Parallel()
	l, down, in := inputWorld(1)
	unfillableUp(l, 0, "outage")
	job := inputJob{&fakeJob{keys: down}, in}
	for range 3 {
		if _, err := forceRec(l, afterClose(), job).BackfillWith(context.Background(), bfDay, []string{"down"}, runner.BackfillOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	for _, r := range l.runs[bfDay] {
		if r.Key == down[0] {
			if r.ErrorCode != "" || r.ReasonCode != "input_unfillable:up" {
				t.Fatalf("row %+v is not a clean inherited row", r)
			}
		}
	}
	if len(job.calls) != 0 {
		t.Fatalf("%d job calls after three backfills, want 0", len(job.calls))
	}
}

func TestInputWaitingDownstreamWaits(t *testing.T) {
	// covers: A4
	t.Parallel()
	l, down, in := inputWorld(1)
	job := inputJob{&fakeJob{keys: down, results: map[contracts.ExpectedKey]contracts.JobResult{down[0]: unRetry}}, in}
	res, err := forceRec(l, afterClose(), job).BackfillWith(context.Background(), bfDay, []string{"down"}, runner.BackfillOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(job.calls) != 0 || len(l.runs[bfDay]) != 0 || l.present[bfDay][down[0]] != "" {
		t.Fatalf("calls %d runs %v mark %q: a waiting key is not run, not recorded and not marked", len(job.calls), l.runs[bfDay], l.present[bfDay][down[0]])
	}
	if line := lineOf(t, res, down[0]); line.ErrorCode != "" || line.Group == runner.GroupRan {
		t.Fatalf("line %+v, want no error code and not a ran line", line)
	}
	// The input arrives: the key runs.
	l.present[bfDay] = map[contracts.ExpectedKey]store.PresentStatus{upKey(0): store.StatusPresent}
	if _, err := forceRec(l, afterClose(), job).BackfillWith(context.Background(), bfDay, []string{"down"}, runner.BackfillOptions{}); err != nil {
		t.Fatal(err)
	}
	if len(job.calls) != 1 {
		t.Fatalf("job calls = %d after the input arrived, want 1", len(job.calls))
	}
}

func TestWaitingAndInheritedNotCountedInBackfillBrake(t *testing.T) {
	// covers: A5
	t.Parallel()
	l, down, in := inputWorld(6)
	delete(in, down[0])
	delete(in, down[1])
	delete(in, down[4])
	delete(in, down[5])
	unfillableUp(l, 3, "window_passed") // down[2] waits (up|s2 not marked), down[3] inherits
	results := map[contracts.ExpectedKey]contracts.JobResult{}
	for _, k := range down {
		results[k] = unRetry
	}
	job := inputJob{&fakeJob{keys: down, results: results}, in}
	res, err := forceRec(l, afterClose(), job).BackfillWith(context.Background(), bfDay, []string{"down"}, runner.BackfillOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// Retryable keys 0, 1 and 4 are three in a row for the brake: the waiting and inherited keys between them neither
	// count nor reset it, so key 5 is not reached.
	if want := []contracts.ExpectedKey{down[0], down[1], down[4]}; !slices.Equal(job.calls, want) {
		t.Fatalf("job ran %v, want %v: %+v", job.calls, want, res.Keys)
	}
	if line := lineOf(t, res, down[5]); line.Group != runner.GroupNotReached || line.ReasonCode != reasonBrokerSilent {
		t.Fatalf("line of key 5 = %+v, want not_reached broker_silent", line)
	}
}

func TestComputeFiguresMissingInputNoRetryLoop(t *testing.T) {
	// covers: A6
	t.Parallel()
	l, down, in := inputWorld(4)
	results := map[contracts.ExpectedKey]contracts.JobResult{}
	for _, k := range down {
		results[k] = miEnd // what the job answers when its input is missing
	}
	job := inputJob{&fakeJob{keys: down, results: results}, in}
	for range 5 {
		if _, err := forceRec(l, afterClose(), job).BackfillWith(context.Background(), bfDay, []string{"down"}, runner.BackfillOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	for _, r := range l.runs[bfDay] {
		if r.ErrorCode == string(contracts.Retryable) {
			t.Fatalf("run %+v ended retryable: the loop of missing inputs is not broken", r)
		}
	}
	if len(job.calls) != 0 {
		t.Fatalf("the job ran %d times with its inputs not there", len(job.calls))
	}
}
