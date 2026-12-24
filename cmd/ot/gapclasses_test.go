package main

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner/sched"
	"github.com/andrewrong/optdesk/internal/store"
)

// dayCountingOps counts the reads of the runs of each day.
type dayCountingOps struct {
	*cgOps
	runsOf map[contracts.Day]int
}

func (o dayCountingOps) Runs(ctx context.Context, day contracts.Day) ([]store.Run, error) {
	o.runsOf[day]++
	return o.cgOps.Runs(ctx, day)
}

// covers: A6
func TestGapSyncerClassesWired(t *testing.T) {
	t.Parallel()
	const old, synced = contracts.Day("2026-11-02"), contracts.Day("2026-11-05")
	for _, c := range []struct {
		dataset string
		read    bool
	}{
		{"obs.option_eod", false},        // live
		{"plan.option_open_item", false}, // latest
		{"obs.price_bar", true},          // backfill
		{"account.capture", true},        // one of its two jobs can fill it
		{"readings.reading", true},       // backfill and derived
	} {
		t.Run(c.dataset, func(t *testing.T) {
			t.Parallel()
			r := newCGRig(t, postNow)
			ops := dayCountingOps{cgOps: newCGOps(), runsOf: map[contracts.Day]int{}}
			if err := r.led.PutGap(t.Context(), store.Gap{DatasetID: c.dataset, Day: old, Reason: "expired"}); err != nil {
				t.Fatal(err)
			}
			syn := newGapSyncers(sched.NewGapSyncer, sched.NewKeyGapSyncer).Full(ops, r.led, r.clk)
			if err := syn.Sync(t.Context(), synced, nil); err != nil {
				t.Fatal(err)
			}
			if got := ops.runsOf[old] > 0; got != c.read {
				t.Errorf("old day read = %v, want %v", got, c.read)
			}
		})
	}
}
