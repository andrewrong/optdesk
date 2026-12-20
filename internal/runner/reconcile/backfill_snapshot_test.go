package reconcile

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store"
)

// readCounter counts the whole-day reads of the ledger.
type readCounter struct {
	*spyLedger
	expected, present, runs atomic.Int32
}

func (c *readCounter) Expected(ctx context.Context, d contracts.Day) ([]contracts.ExpectedKey, string, error) {
	c.expected.Add(1)
	return c.spyLedger.Expected(ctx, d)
}

func (c *readCounter) Present(ctx context.Context, d contracts.Day) (map[contracts.ExpectedKey]store.PresentStatus, error) {
	c.present.Add(1)
	return c.spyLedger.Present(ctx, d)
}

func (c *readCounter) Runs(ctx context.Context, d contracts.Day) ([]store.Run, error) {
	c.runs.Add(1)
	return c.spyLedger.Runs(ctx, d)
}

// snapJob is a dependent job with upstreams that declares the input keys of its keys.
type snapJob struct {
	depJob
	in map[contracts.ExpectedKey][]contracts.ExpectedKey
}

func (j snapJob) Inputs(k contracts.ExpectedKey) []contracts.ExpectedKey { return j.in[k] }

func newSnapJob(id string, after []string, keys []contracts.ExpectedKey, in map[contracts.ExpectedKey][]contracts.ExpectedKey) snapJob {
	d := dep(0, keys...)
	d.id, d.after = id, after
	return snapJob{depJob: d, in: in}
}

// threeUpstreams are three jobs of one key each, all marked present on bfDay.
func threeUpstreams(l *spyLedger) (jobs []contracts.Job, keys []contracts.ExpectedKey) {
	l.present[bfDay] = map[contracts.ExpectedKey]store.PresentStatus{}
	for i := 1; i <= 3; i++ {
		k := contracts.ExpectedKey{DatasetID: fmt.Sprintf("u%d", i), SubjectKey: "x"}
		jobs = append(jobs, &fakeJob{id: fmt.Sprintf("u%d", i), keys: []contracts.ExpectedKey{k}})
		keys = append(keys, k)
		l.present[bfDay][k] = store.StatusPresent
	}
	return jobs, keys
}

// ledgerReadsOf is the whole-day reads of one BackfillWith of n keys of a job with three upstreams and inputs.
func ledgerReadsOf(t *testing.T, n int) (expected, present, runs int32) {
	t.Helper()
	l := bfSetup(bfDay)
	ups, upKeys := threeUpstreams(l)
	down := unKeys("down", n)
	in := map[contracts.ExpectedKey][]contracts.ExpectedKey{}
	for _, k := range down {
		in[k] = upKeys[:1]
	}
	l.expected[bfDay] = append(append([]contracts.ExpectedKey(nil), upKeys...), down...)
	d := newSnapJob("d", []string{"u1", "u2", "u3"}, down, in)
	c := &readCounter{spyLedger: l}
	res, err := forceRec(c, afterClose(), append(ups, d)...).BackfillWith(context.Background(), bfDay, nil, runner.BackfillOptions{Job: "d"})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.calls) != n || len(res.Filled) != n {
		t.Fatalf("n=%d: job ran %d times, filled %d", n, len(d.calls), len(res.Filled))
	}
	return c.expected.Load(), c.present.Load(), c.runs.Load()
}

func TestBackfillWithLedgerReadsDoNotGrowWithKeys(t *testing.T) {
	// covers: A1
	t.Parallel()
	e10, p10, r10 := ledgerReadsOf(t, 10)
	e60, p60, r60 := ledgerReadsOf(t, 60)
	if r60 != r10 || e60 != e10 {
		t.Fatalf("reads of 60 keys: runs %d expected %d; of 10 keys: runs %d expected %d, want the same", r60, e60, r10, e10)
	}
	if p60-p10 > 50 {
		t.Fatalf("present reads %d for 60 keys, %d for 10: more than one more per key", p60, p10)
	}
}

// hookDep is a snapJob that calls hook with the key before each run.
type hookDep struct {
	snapJob
	hook func(contracts.ExpectedKey)
}

func (j hookDep) Run(ctx context.Context, d contracts.Day, k []contracts.ExpectedKey) contracts.JobResult {
	j.hook(k[0])
	return j.fakeJob.Run(ctx, d, k)
}

func TestBackfillWithSeesUpstreamEndAfterRefresh(t *testing.T) {
	// covers: A2
	t.Parallel()
	upKey := contracts.ExpectedKey{DatasetID: "u", SubjectKey: "x"}
	k1, k2 := contracts.ExpectedKey{DatasetID: "d", SubjectKey: "1"}, contracts.ExpectedKey{DatasetID: "d", SubjectKey: "2"}
	l := bfSetup(bfDay, upKey, k1, k2)
	clk := clockwork.NewFakeClockAt(utc("2026-11-06T00:00:00Z"))
	d := hookDep{snapJob: newSnapJob("d", []string{"up"}, []contracts.ExpectedKey{k1, k2}, nil)}
	d.hook = func(k contracts.ExpectedKey) {
		if k != k1 {
			return
		}
		// Another task finishes the upstream while this key runs, and 31 s pass.
		if err := l.MarkPresent(context.Background(), bfDay, upKey, store.StatusPresent); err != nil {
			t.Error(err)
		}
		clk.Advance(31 * time.Second)
	}
	up := &fakeJob{id: "up", keys: []contracts.ExpectedKey{upKey}}
	if _, err := forceRec(l, clk, up, d).BackfillWith(context.Background(), bfDay, nil, runner.BackfillOptions{Job: "d"}); err != nil {
		t.Fatal(err)
	}
	if got := rowOf(t, l.fakeLedger, bfDay, k1).ReasonCode; got != reasonUpstreamMissing {
		t.Fatalf("first key reason %q, want %q", got, reasonUpstreamMissing)
	}
	if got := rowOf(t, l.fakeLedger, bfDay, k2).ReasonCode; got != reasonBackfill {
		t.Fatalf("second key reason %q, want %q: the upstream was done", got, reasonBackfill)
	}
}

func TestBackfillWithInputVerdictUsesSnapshot(t *testing.T) {
	// covers: A3
	t.Parallel()
	l, down, in := inputWorld(3)
	unfillableUp(l, 1, "window_passed")
	l.present[bfDay][upKey(2)] = store.StatusPresent // up|s0 is not marked
	job := inputJob{&fakeJob{keys: down}, in}
	res, err := forceRec(l, afterClose(), job).BackfillWith(context.Background(), bfDay, []string{"down"}, runner.BackfillOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if line := lineOf(t, res, down[0]); line.Group != runner.GroupNotReached || line.ReasonCode != reasonInputWaiting {
		t.Fatalf("key 0 line %+v, want not_reached input_waiting", line)
	}
	if line := lineOf(t, res, down[1]); line.Group != runner.GroupUnfillable || line.ReasonCode != "input_unfillable:up" {
		t.Fatalf("key 1 line %+v, want unfillable input_unfillable:up", line)
	}
	if line := lineOf(t, res, down[2]); line.Group != runner.GroupRan || line.Mark != string(store.StatusPresent) {
		t.Fatalf("key 2 line %+v, want ran and present", line)
	}
}

func TestBackfillWithSnapshotSeesOwnWrites(t *testing.T) {
	// covers: A4
	t.Parallel()
	base := contracts.ExpectedKey{DatasetID: "0", SubjectKey: "k"}
	first := contracts.ExpectedKey{DatasetID: "a", SubjectKey: "s"}
	second := contracts.ExpectedKey{DatasetID: "b", SubjectKey: "s"}
	l := bfSetup(bfDay, base, first, second)
	l.present[bfDay] = map[contracts.ExpectedKey]store.PresentStatus{base: store.StatusPresent}
	z := &fakeJob{id: "z", keys: []contracts.ExpectedKey{base}}
	// "a" reads base, so the snapshot is taken before it runs; "b" reads what "a" wrote in this call.
	a := inputJob{&fakeJob{id: "a", keys: []contracts.ExpectedKey{first}}, map[contracts.ExpectedKey][]contracts.ExpectedKey{first: {base}}}
	b := inputJob{&fakeJob{id: "b", keys: []contracts.ExpectedKey{second}}, map[contracts.ExpectedKey][]contracts.ExpectedKey{second: {first}}}
	res, err := forceRec(l, afterClose(), z, a, b).BackfillWith(context.Background(), bfDay, nil, runner.BackfillOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(a.calls) != 1 || len(b.calls) != 1 {
		t.Fatalf("a ran %d times, b %d, want 1 and 1: %+v", len(a.calls), len(b.calls), res.Keys)
	}
}
