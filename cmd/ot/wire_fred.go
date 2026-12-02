package main

import (
	"context"
	"fmt"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/fredseries"
	"github.com/andrewrong/optdesk/internal/sources/nyfed"
	"github.com/andrewrong/optdesk/internal/store/observation"
	"github.com/andrewrong/optdesk/internal/store/observationpg"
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
			jc.f.obs = openFredObservations(ctx, a, jc)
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
	j, err := fredseries.NewWithObservations(f.src, second, f.obs, f.ser, f.clk)
	if err != nil {
		return nil, fmt.Errorf("build fred_series job failed: %w", err)
	}
	return j, nil
}

// openFredObservations opens the observation store with the runner line for fred_series; a build without the real
// stores, or a store that does not open, leaves the job on the series store alone (logged, never fatal).
func openFredObservations(ctx context.Context, a *app, jc *jobCtx) observation.Store {
	if a.deps.openJobRun == nil || jc.cfg.runnerDSN == "" {
		return nil
	}
	st, err := observationpg.Open(ctx, jc.cfg.runnerDSN)
	if err != nil {
		a.log.Warn("observation store not opened for fred_series", "component", "ot", "status", "failed")
		return nil
	}
	jc.extra.addCloser(st)
	return st
}
