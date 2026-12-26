package main

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/fxrefresh"
	"github.com/andrewrong/optdesk/internal/jobs/spotrefresh"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/sched"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/bar"
)

// awayBroker fails every snapshot and counts them.
type awayBroker struct {
	broker.Broker
	asked int
}

func (b *awayBroker) ResolveContract(_ context.Context, c broker.Contract) (broker.Resolved, error) {
	c.ConID = 1
	return broker.Resolved{Listed: true, Contract: c}, nil
}

func (b *awayBroker) Snapshot(context.Context, broker.Kind, []broker.Contract) ([]broker.Quote, error) {
	b.asked++
	return nil, pubDown{}
}

type noRates struct{}

func (noRates) UpsertFxRatesIntraday(context.Context, []contracts.FxRate, string) (bar.FxWriteCount, error) {
	return bar.FxWriteCount{}, nil
}

// covers: A5
func TestIntradayJobsRunOnScheduleOnly(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 12, 24, 14, 30, 0, 0, time.UTC) // the first slot, 09:30 in New York
	w := newAD(start)
	w.ledger = swLedger{newOpsMem("2026-12-23")}
	gateway := &awayBroker{}
	w.make = func(t *testing.T) []contracts.Job {
		t.Helper()
		j, err := fxrefresh.NewIntraday(gateway, noRates{}, w.clk)
		if err != nil {
			t.Fatal(err)
		}
		return []contracts.Job{j}
	}
	day := contracts.Day("2026-12-24")
	ops := w.ledger.opsMem
	ops.windows[fxDataset+"|"+string(day)] = store.Window{OpenAt: start, CloseAt: start.Add(7 * time.Hour)}
	w.boot(t)
	first := gateway.asked
	if first == 0 {
		t.Fatal("the job of the first slot did not run")
	}

	for range 5 { // up to 14:55: no retry
		w.clk.Advance(5 * time.Minute)
		w.check(t)
	}
	if got := gateway.asked; got != first {
		t.Errorf("asked %d times before the next slot, want %d", got, first)
	}
	w.clk.Advance(5 * time.Minute)
	w.check(t)
	if got := gateway.asked; got != 2*first {
		t.Errorf("asked %d times after the second slot, want %d: the first slot is not filled", got, 2*first)
	}

	// The window of the day's rate is over: the failed slots are no gap.
	ops.windows[fxDataset+"|"+string(day)] = store.Window{CloseAt: start}
	led := &gapWriteLedger{cgLedger: newCGRig(t, postNow, barsContract("2026-11-02", "AAPL")).led}
	syncers := newGapSyncers(sched.NewGapSyncer, sched.NewKeyGapSyncer)
	syncers.SetLedger(w.host)
	if err := syncers.Full(ops, led, w.clk).Sync(t.Context(), day, nil); err != nil {
		t.Fatal(err)
	}
	if open := led.open(); len(open) != 0 {
		t.Errorf("gaps %+v, want none", open)
	}
}

// covers: A5
func TestIntradayJobsRunOnScheduleOnlySpot(t *testing.T) {
	t.Parallel()
	w := newAD(time.Date(2026, 12, 24, 14, 0, 0, 0, time.UTC)) // the open, the first slot
	gateway := &awayBroker{}
	w.make = func(t *testing.T) []contracts.Job {
		t.Helper()
		list := &fakeListReader{rows: listRowsOf(jobs.WatchEntry{Market: "US", Contract: broker.Contract{Symbol: "AAA",
			SecType: "STK", Exchange: "SMART", Currency: "USD", ConID: 1}})}
		js, err := spotrefresh.New(spotrefresh.Deps{Broker: gateway, Calendar: w.cal, Resolver: storedInst{},
			Writer: spotWireSnap{}, Lister: spotLister{list}, Clock: w.clk})
		if err != nil {
			t.Fatal(err)
		}
		return slices.DeleteFunc(js, func(j contracts.Job) bool { return j.ID() != "spot_refresh_us" })
	}
	w.ledger.windows[spotDataset+"|"+string(opDay)] = store.Window{OpenAt: w.clk.Now(),
		CloseAt: w.clk.Now().Add(7 * time.Hour)}

	// slot is the start the scheduler makes for a repeated job.
	slot := func() {
		t.Helper()
		c, ok := w.rec.(interface {
			CheckSlot(context.Context, contracts.Day, []string, runner.Spawn) error
		})
		if !ok {
			t.Fatal("the reconciler has no slot check")
		}
		var runs sync.WaitGroup
		spawn := func(_ string, run func(context.Context)) { runs.Go(func() { run(t.Context()) }) }
		if err := c.CheckSlot(t.Context(), opDay, []string{"spot_refresh_us"}, spawn); err != nil {
			t.Fatal(err)
		}
		runs.Wait()
	}

	w.start(t)
	slot()
	if gateway.asked != 1 {
		t.Fatalf("asked %d times at the first slot, want 1", gateway.asked)
	}
	w.clk.Advance(30 * time.Second)
	slot()
	if gateway.asked != 1 {
		t.Errorf("asked %d times within the failed slot, want 1", gateway.asked)
	}
	w.clk.Advance(30 * time.Second)
	slot()
	if gateway.asked != 2 {
		t.Errorf("asked %d times at the second slot, want 2: the first is not filled", gateway.asked)
	}
}
