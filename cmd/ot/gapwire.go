package main

import (
	"context"

	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/reconcile"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/observation"
	"github.com/andrewrong/optdesk/internal/store/observationpg"
)

// datasetContracts are the dataset contracts the runner reads gaps for. A key of a dataset with no contract keeps the
// ledger's answer; the FRED contracts are declared by the migration that follows (docs/design/data-completeness.md).
func datasetContracts() []completeness.Contract { return nil }

// observationSource is the store of raw observations and the attempt ledger behind the gap reader.
type observationSource interface {
	observation.Store
	observation.Ledger
}

// startGapSource opens the observation store with the runner line. Like the job-run ledger it is opened only where
// the real stores are wired (deps hold the opener); a store that does not open leaves the runner on its ledger, which
// is logged. The returned func releases the store.
func startGapSource(ctx context.Context, a *app, dsn string) (observationSource, func()) {
	if a.deps.openJobRun == nil {
		return nil, func() {}
	}
	st, err := observationpg.Open(ctx, dsn)
	if err != nil {
		a.log.Warn("observation store not opened", "component", "ot", "status", "failed")
		return nil, func() {}
	}
	return st, func() { _ = st.Close() }
}

// withGaps gives the gap reader to the reconciler and backfiller (catch-up, the repair button and ot backfill all
// run through them), and the attempt ledger to the key runner. A nil source or no contract gives nothing.
func withGaps(src observationSource, cs []completeness.Contract, kr runner.KeyRunner) func(runner.Reconciler, runner.Backfiller) {
	reconcile.WithAttemptLedger(kr, attemptLedgerOf(src))
	return func(r runner.Reconciler, bf runner.Backfiller) {
		g := gapReaderOf(src, cs)
		reconcile.WithGapReader(r, g)
		reconcile.WithGapReader(bf, g)
	}
}

func attemptLedgerOf(src observationSource) observation.Ledger {
	if src == nil {
		return nil
	}
	return src
}

func gapReaderOf(src observationSource, cs []completeness.Contract) reconcile.GapReader {
	if src == nil || len(cs) == 0 {
		return nil
	}
	return reconcile.ContractGaps{Contracts: cs, Store: src}
}
