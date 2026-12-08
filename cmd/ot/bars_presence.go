package main

import (
	"context"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/barsrefresh"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/presence"
)

// barsDatasetID is the dataset of the bars package presence registers.
const barsDatasetID = "obs.price_bar"

// barsPresence is package presence seen by bars_refresh.
type barsPresence struct{ r *presence.Reader }

// Present implements barsrefresh.Presence: the key has a usable bar for day in obs.price_bar.
func (p barsPresence) Present(ctx context.Context, key string, day contracts.Day) (bool, error) {
	got, err := p.r.Lookup(ctx, barsDatasetID, key, completeness.ObservationDay(day))
	return got.Present, err
}

// openBarsPresence opens the presence reader of bars_refresh on the runner line, which can read the instrument names;
// a build without the real stores, or a reader that does not open, leaves the job on its stored rows (logged).
func openBarsPresence(ctx context.Context, a *app, cfg runOnceConfig, extra *closerSet) barsrefresh.Presence {
	if a.deps.openJobRun == nil || cfg.runnerDSN == "" {
		return nil
	}
	r, err := presence.Open(ctx, cfg.runnerDSN)
	if err != nil {
		a.log.Warn("presence not opened for bars_refresh", "component", "ot", "status", "failed", "err", causeText(err))
		return nil
	}
	extra.addCloser(r)
	return barsPresence{r}
}

// withBarsPresence gives j, a bars_refresh job, the presence source of the factory, if there is one.
func (f jobFactory) withBarsPresence(j contracts.Job) contracts.Job {
	if f.presence == nil {
		return j
	}
	out, err := barsrefresh.WithPresence(j, f.presence)
	if err != nil {
		return j
	}
	return out
}
