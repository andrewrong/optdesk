package reconcile

import (
	"context"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// upstreamState reads the state of upstream id for the day of dc. ends holds the upstreams whose run just
// ended ok in the triggering call, which wins over the ledger; any other end is read from the ledger.
func (r *reconciler) upstreamState(ctx context.Context, dc *dayCtx, id string, ends map[string]bool) (upState, error) {
	if ok, has := ends[id]; has && ok {
		return upOK, nil // a failed end is read from the ledger below (upstreamEnded)
	}
	if dc.running(id) {
		return upRunning, nil
	}
	job := r.jobByID(id)
	if job == nil {
		return upOK, nil // an id no job answers to is not an order
	}
	d := r.upstreamDay(ctx, dc, job)
	if d == "" {
		return upMissing, nil
	}
	var keys []contracts.ExpectedKey
	if d == dc.day {
		keys = dc.keysOf(id)
	} else if ks, _, err := planOf(ctx, job, d); err == nil {
		keys = ks
	}
	if len(keys) == 0 {
		return upMissing, nil
	}
	if _, ok := ledgeredOf(job); ok {
		return ledgerUpstream(ctx, job, d, keys)
	}
	present, byKey, err := r.upstreamDayState(ctx, dc, d)
	if err != nil {
		return upMissing, err
	}
	now := r.clk.Now()
	all, live := true, false
	for _, k := range keys {
		if _, ok := present[k]; !ok {
			all = false
		}
		for _, run := range byKey[k] {
			if run.Status == store.RunRunning && !run.LeaseUntil.Before(now) {
				live = true
			}
		}
	}
	switch {
	case all:
		return upOK, nil
	case live:
		return upRunning, nil
	}
	return r.upstreamEnded(ctx, dc, job, d, keys, present, byKey)
}
