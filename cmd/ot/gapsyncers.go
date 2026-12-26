package main

import (
	"context"
	"slices"
	"sync"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/reconcile"
	"github.com/andrewrong/optdesk/internal/runner/sched"
	"github.com/andrewrong/optdesk/internal/runner/shared"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/jonboulle/clockwork"
)

// gapSyncers is the one constructor of every production gap syncer. The scheduler's syncer and the job console's
// key syncer both read the store through the same reader, so over unchanged facts they agree and neither opens or
// clears a gap the other would undo. The reader is known only after the console host is built (the catch-up
// contracts need the host), so the syncers hold a late reader that SetReader fills.
type gapSyncers struct {
	full   func(store.OpsLedger, store.SchedulerLedger, clockwork.Clock) runner.GapSyncer
	keys   runner.NewKeyGapSyncerFunc
	reader reconcile.GapReader // a *lateGapReader; held as the interface so no concrete type of ot is handed to sched
	late   *lateGapReader
	fault  *faultSlot // the immediate error alert both syncers run after a sync; SetFaultAlerter fills it
	// host tells which datasets the work ledger keeps; nil: none.
	host *consoleHost
}

func newGapSyncers(full func(store.OpsLedger, store.SchedulerLedger, clockwork.Clock) runner.GapSyncer, keys runner.NewKeyGapSyncerFunc) *gapSyncers {
	l := &lateGapReader{}
	return &gapSyncers{full: full, keys: keys, reader: l, late: l, fault: &faultSlot{}}
}

// SetReader gives every syncer built by g, before or after this call, the reader. A nil reader leaves them on the ledger.
func (g *gapSyncers) SetReader(r reconcile.GapReader) { g.late.set(r) }

// SetFaultAlerter gives every syncer built by g, before or after this call, the alerter of failed runs.
func (g *gapSyncers) SetFaultAlerter(f *faultAlerter) { g.fault.set(f) }

// SetLedger gives the syncers the console host whose work ledger keeps some datasets: they open no gap for those.
func (g *gapSyncers) SetLedger(h *consoleHost) { g.host = h }

// ledgerKeeps reports whether an account or option job of the work ledger keeps the dataset, or a job that runs by its
// schedule alone writes it. It is asked at each sync: the
// ledger is built after the syncers.
func (g *gapSyncers) ledgerKeeps(dataset string) bool {
	if g.host == nil {
		return false
	}
	l := g.host.workOf()
	return l.keepsDays(dataset) || slices.Contains(l.scheduledDatasets(), dataset)
}

// Full builds the scheduler's syncer. Its recheck of old gaps leaves out the datasets that cannot be filled for a past
// day (finalDataset).
func (g *gapSyncers) Full(ops store.OpsLedger, sl store.SchedulerLedger, clk clockwork.Clock) runner.GapSyncer {
	s := g.full(ops, sl, clk)
	sched.WithGapReader(s, g.reader)
	sched.WithLedgerDatasets(s, g.ledgerKeeps)
	sched.WithFinalDatasets(s, finalDataset)
	sched.WithPausedReason(s, reasonBrokerDown)
	return faultSyncer{full: s, ops: ops, alert: g.fault}
}

// Keys builds the key syncer of the job console; its type is runner.NewKeyGapSyncerFunc.
func (g *gapSyncers) Keys(ops store.OpsLedger, sl store.SchedulerLedger, clk clockwork.Clock) runner.KeyGapSyncer {
	s := g.keys(ops, sl, clk)
	sched.WithGapReader(s, g.reader)
	sched.WithLedgerDatasets(s, g.ledgerKeeps)
	return faultSyncer{keys: s, ops: ops, alert: g.fault}
}

// lateGapReader reads through the reader set last; until one is set it knows no contract, so every key keeps the
// ledger's answer.
type lateGapReader struct {
	mu sync.RWMutex
	r  shared.GapReader
}

func (l *lateGapReader) set(r shared.GapReader) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.r = r
}

// KeyStates implements shared.GapReader.
func (l *lateGapReader) KeyStates(ctx context.Context, day contracts.Day) (map[contracts.ExpectedKey]shared.KeyState, error) {
	l.mu.RLock()
	r := l.r
	l.mu.RUnlock()
	if r == nil {
		return nil, nil
	}
	return r.KeyStates(ctx, day)
}

// gapSyncersOf is the kit over the constructors of the deps; the production assembly builds it once per run.
func gapSyncersOf(d deps) *gapSyncers { return newGapSyncers(d.newGapSyncer, d.newKeyGapSyncer) }
