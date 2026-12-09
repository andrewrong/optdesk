package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner/sched"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/jonboulle/clockwork"
)

// gapWriteLedger counts the open and close writes of the gap ledger.
type gapWriteLedger struct {
	*cgLedger
	writes atomic.Int32
}

func (l *gapWriteLedger) PutGap(ctx context.Context, g store.Gap) error {
	l.writes.Add(1)
	return l.cgLedger.PutGap(ctx, g)
}

func (l *gapWriteLedger) ClearGap(ctx context.Context, g store.Gap) error {
	l.writes.Add(1)
	return l.cgLedger.ClearGap(ctx, g)
}

// gapFactsRig is a day whose store holds the value of every key while the run ledger still shows a retryable
// run after the window closed: only a syncer that reads the store sees no gap.
func gapFactsRig(t *testing.T) (*cgRig, *cgOps, contracts.Day) {
	t.Helper()
	const day = contracts.Day("2026-11-04")
	r := newCGRig(t, postNow, barsContract("2026-11-02", "AAPL", "MSFT"))
	r.valid(t, "obs.price_bar", "AAPL", cgDays("2026-11-02", "2026-11-05")...)
	r.valid(t, "obs.price_bar", "MSFT", cgDays("2026-11-02", "2026-11-05")...)
	ops := newCGOps()
	ops.windows["obs.price_bar"] = ny(4, 19, 0)
	key := contracts.ExpectedKey{DatasetID: "obs.price_bar", SubjectKey: "MSFT"}
	ops.runs[day] = []store.Run{{ID: "r1", Day: day, Key: key, Status: store.RunDone, ErrorCode: string(contracts.Retryable)}}
	return r, ops, day
}

func TestConsoleAndSchedulerGapSyncAgree(t *testing.T) {
	// covers: A4
	t.Parallel()
	r, ops, day := gapFactsRig(t)
	led := &gapWriteLedger{cgLedger: r.led}
	syn := newGapSyncers(sched.NewGapSyncer, sched.NewKeyGapSyncer)
	console := syn.Keys(ops, led, r.clk) // the console host is built before the contracts are known
	syn.SetReader(gapReaderOf(r.st, r.cs))
	scheduler := syn.Full(ops, led, r.clk)
	for i := range 3 {
		if err := scheduler.Sync(t.Context(), day, nil); err != nil {
			t.Fatal(err)
		}
		if err := console.SyncKeys(t.Context(), day); err != nil {
			t.Fatal(err)
		}
		if n := led.writes.Load(); n != 0 {
			t.Fatalf("round %d: %d gap writes over unchanged facts (open %+v), want none", i, n, led.open())
		}
	}
}

func TestEveryWiredGapSyncerHasReader(t *testing.T) {
	// covers: A5
	t.Parallel()
	for _, tc := range []struct {
		name  string
		build func(s *gapSyncers, ops store.OpsLedger, led store.SchedulerLedger, clk clockwork.Clock) func(context.Context, contracts.Day) error
		late  bool
	}{
		{"full, built after the reader", fullSyncOf, false},
		{"keys, built after the reader", keysSyncOf, false},
		{"keys, built before the reader", keysSyncOf, true},
		{"full, built before the reader", fullSyncOf, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r, ops, day := gapFactsRig(t)
			led := &gapWriteLedger{cgLedger: r.led}
			syn := newGapSyncers(sched.NewGapSyncer, sched.NewKeyGapSyncer)
			var sync func(context.Context, contracts.Day) error
			if tc.late {
				sync = tc.build(syn, ops, led, r.clk)
				syn.SetReader(gapReaderOf(r.st, r.cs))
			} else {
				syn.SetReader(gapReaderOf(r.st, r.cs))
				sync = tc.build(syn, ops, led, r.clk)
			}
			if err := sync(t.Context(), day); err != nil {
				t.Fatal(err)
			}
			if got := led.open(); len(got) != 0 || led.writes.Load() != 0 {
				t.Fatalf("open gaps %+v after %d writes, want none: the store holds every value", got, led.writes.Load())
			}
		})
	}
}

func fullSyncOf(s *gapSyncers, ops store.OpsLedger, led store.SchedulerLedger, clk clockwork.Clock) func(context.Context, contracts.Day) error {
	g := s.Full(ops, led, clk)
	return func(ctx context.Context, day contracts.Day) error { return g.Sync(ctx, day, nil) }
}

func keysSyncOf(s *gapSyncers, ops store.OpsLedger, led store.SchedulerLedger, clk clockwork.Clock) func(context.Context, contracts.Day) error {
	return s.Keys(ops, led, clk).SyncKeys
}

// TestProductionBuildsGapSyncersOnlyThroughTheKit keeps a syncer without a reader out of the production assembly.
func TestProductionBuildsGapSyncersOnlyThroughTheKit(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || f == "gapsyncers.go" {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, call := range []string{"deps.newKeyGapSyncer", "deps.newGapSyncer", "d.newKeyGapSyncer", "d.newGapSyncer"} {
			if strings.Contains(string(b), call) {
				t.Errorf("%s uses %s directly; build gap syncers with newGapSyncers (gapsyncers.go)", f, call)
			}
		}
	}
}
