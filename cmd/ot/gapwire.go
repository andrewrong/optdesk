package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/fredseries"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/reconcile"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/gapview"
	"github.com/andrewrong/optdesk/internal/store/gapviewstore"
	"github.com/andrewrong/optdesk/internal/store/observation"
)

// datasetContracts are the dataset contracts the runner reads gaps for. A key of a dataset with no contract keeps the
// ledger's answer; the FRED daily, weekly and monthly series are declared first (docs/design/data-completeness.md).
func datasetContracts(ctx context.Context, log *slog.Logger, cal clock.Calendar, watch []jobs.WatchEntry) []completeness.Contract {
	cs, err := fredContracts()
	if err != nil {
		log.Warn("fred contracts not built", "component", "ot", "dataset", "obs.series_point", "error", err.Error())
		return nil
	}
	if cal == nil {
		return cs
	}
	more, err := catchUpContracts(ctx, log, cal, watch)
	if err != nil {
		log.Warn("catch-up contracts not built", "component", "ot", "error", err.Error())
		return cs
	}
	return append(cs, more...)
}

// fredContracts are the contracts of the fred_series job.
func fredContracts() ([]completeness.Contract, error) {
	cs, err := fredseries.Contracts()
	if err != nil {
		return nil, fmt.Errorf("fred contracts: %w", err)
	}
	return cs, nil
}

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
	st, err := openObservation(ctx, dsn)
	if err != nil {
		a.log.Warn("observation store not opened", "component", "ot", "status", "failed", "err", causeText(err))
		return nil, func() {}
	}
	return withIssuerAliases(st, pageWatch(a)), func() { _ = st.Close() }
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

// householdGapDataset is the dataset whose gaps the household card lists; without a contract for it the card lists none.
const householdGapDataset = "account.nav"

// pageGapReader is the gap reader the pages read: the store's answer under the contracts. A nil source or no contract
// gives nil, and the pages keep the ledger cells.
func pageGapReader(src observationSource, cs []completeness.Contract) gapview.Reader {
	if src == nil || len(cs) == 0 {
		return nil
	}
	return gapviewstore.Reader{Contracts: cs, Store: src}
}

// openPageGaps opens the observation store for the pages (closed with the other page readers) and returns the gap
// reader over it. Like startGapSource it opens only where the real stores are wired and a contract exists; a store
// that does not open leaves the pages on their ledger cells, which is logged.
func openPageGaps(ctx context.Context, a *app, dsn string, cal clock.Calendar, track func(io.Closer, error) bool) gapview.Reader {
	cs := datasetContracts(ctx, a.log, cal, pageWatch(a))
	if a.deps.openJobRun == nil || len(cs) == 0 {
		return nil
	}
	st, err := openObservation(ctx, dsn)
	if !track(st, err) {
		a.log.Warn("observation store not opened for pages", "component", "ot", "status", "failed", "err", causeText(err))
		return nil
	}
	return pageGapReader(withIssuerAliases(st, pageWatch(a)), cs)
}

// fredOnlyContracts are the FRED contracts, for the scheduler, whose catch-up contracts come from startContractPass.
func fredOnlyContracts() []completeness.Contract {
	cs, err := fredContracts()
	if err != nil {
		return nil
	}
	return cs
}

// pageWatch is the watch list the page contracts name; a list that cannot be read is logged and gives none.
func pageWatch(a *app) []jobs.WatchEntry {
	w, err := loadWatch(a)
	if err != nil {
		a.log.Warn("watch list not read for page gaps", "component", "ot", "error", err.Error())
		return nil
	}
	return w
}
