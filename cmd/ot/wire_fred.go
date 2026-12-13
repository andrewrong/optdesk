package main

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/fredseries"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/sources"
	"github.com/andrewrong/optdesk/internal/sources/nyfed"
	"github.com/andrewrong/optdesk/internal/store/observation"
)

// Design: docs/design/ot-wire-split.md#Decisions 2 and 7.

func init() {
	registerJob(jobFamily{
		id: jobFredSeries, order: 10,
		startOff: func(cfg runOnceConfig, _ bool) string {
			if cfg.fredKey == "" {
				return reasonNoFredKey
			}
			return ""
		},
		build: func(ctx context.Context, a *app, jc *jobCtx) (contracts.Job, string, error) {
			if a.capture == nil { // the check keeps the raw observations out of the store too
				jc.f.obs = openFredObservations(ctx, a, jc)
			}
			j, err := jc.f.fred()
			return j, "", err
		},
	})
}

// fred builds the job with the NY Fed source as its second source, on every path. The deps hook
// newFredSeries is not used: wire.go is not edited, so it cannot carry the second source.
func (f jobFactory) fred() (contracts.Job, error) {
	return f.fredWithSecond(nyfed.Config{Clock: f.clk})
}

// fredWithSecond builds the job with the NY Fed source made from cfg as its second source.
func (f jobFactory) fredWithSecond(cfg nyfed.Config) (contracts.Job, error) {
	second, err := nyfed.New(cfg)
	if err != nil {
		return nil, fmt.Errorf("build fred_series second source failed: %w", err)
	}
	j, err := fredseries.NewWithObservations(f.fredAdapterSource(), second, f.obs, f.ser, f.clk)
	if err != nil {
		return nil, fmt.Errorf("build fred_series job failed: %w", err)
	}
	fredseries.WithSourceOrder(j, f.order)
	return j, nil
}

// fredAdapterSource puts the FRED client behind the source router, so the job asks an adapter and never the client.
// The rank is the series_point entry of the source order file, limited to the adapters built here.
// Without a FRED client it is nil and the job refuses to build, as before.
func (f jobFactory) fredAdapterSource() sources.Source {
	if f.src == nil {
		return nil
	}
	r, err := shared.NewRouter(slog.Default(), map[string]sources.Adapter{"fred": shared.NewFREDAdapter(f.src, f.clk)}, routerRank(f.order, "fred"), nil)
	if err != nil {
		if f.log != nil {
			f.log.Warn("fred source router not built", "component", "ot", "status", "failed", "err", causeText(err))
		}
		return nil
	}
	return shared.SeriesSource(r)
}

// openFredObservations opens the observation store with the runner line for fred_series; a build without the real
// stores, or a store that does not open, leaves the job on the series store alone (logged, never fatal).
func openFredObservations(ctx context.Context, a *app, jc *jobCtx) observation.Store {
	if a.deps.openJobRun == nil || jc.cfg.runnerDSN == "" {
		return nil
	}
	st, err := openObservation(ctx, jc.cfg.runnerDSN)
	if err != nil {
		a.log.Warn("observation store not opened for fred_series", "component", "ot", "status", "failed", "err", causeText(err))
		return nil
	}
	jc.extra.addCloser(st)
	return st
}
