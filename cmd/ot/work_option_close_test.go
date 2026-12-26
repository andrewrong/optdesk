package main

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/optioneod"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// The world of the ledger's tests of option_eod: the job the factory wires, over a broker of one stock whose chain
// takes two calls. The session of 12-24 closes at 21:00 UTC, so the pull is due at 18:00.

var eodDue = time.Date(2026, 12, 24, 18, 0, 0, 0, time.UTC)

// eodBroker quotes every contract and counts how often each was asked. option, when set, sees each call of option
// quotes (from 1) before it is answered: an error fails the call, silent answers no field.
type eodBroker struct {
	broker.Broker
	now    func() time.Time
	option func(call int) (silent bool, err error)

	mu    sync.Mutex
	calls int
	asked map[int64]int
}

func (b *eodBroker) ListChains(context.Context, broker.Contract) ([]broker.Chain, error) {
	var strikes []string
	for s := 80; s <= 105; s++ {
		strikes = append(strikes, strconv.Itoa(s))
	}
	return []broker.Chain{{Exchange: "SMART", TradingClass: "AAA", Multiplier: "100",
		Expirations: []string{"20270115", "20270129"}, Strikes: strikes}}, nil
}

func (b *eodBroker) ResolveContract(_ context.Context, c broker.Contract) (broker.Resolved, error) {
	strike, err := strconv.ParseInt(c.Strike, 10, 64)
	expiry, err2 := strconv.ParseInt(c.Expiry, 10, 64)
	if err != nil || err2 != nil {
		return broker.Resolved{}, nil
	}
	c.ConID = strike*1000 + expiry%100*10
	if c.Right == "P" {
		c.ConID++
	}
	return broker.Resolved{Listed: true, Contract: c}, nil
}

func (b *eodBroker) Snapshot(_ context.Context, kind broker.Kind, cs []broker.Contract) ([]broker.Quote, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	silent := false
	var failed error
	if kind == broker.KindOptionEod {
		b.calls++
		for _, c := range cs {
			b.asked[c.ConID]++
		}
		if b.option != nil {
			silent, failed = b.option(b.calls)
		}
	}
	if failed != nil {
		return nil, failed
	}
	out := make([]broker.Quote, len(cs))
	for i, c := range cs {
		px := 100.0
		out[i] = broker.Quote{Contract: c, Status: broker.StatusOK, MarketDataType: 1, Generation: 1,
			ReceivedAt: b.now(), Last: &px, Bid: &px, Ask: &px}
		if silent {
			out[i] = broker.Quote{Contract: c, Status: broker.StatusNoData, MarketDataType: 1, ReceivedAt: b.now()}
		}
	}
	return out, nil
}

// times are how often the contracts were asked: how many were asked once, twice, and so on.
func (b *eodBroker) times() map[int]int {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := map[int]int{}
	for _, n := range b.asked {
		out[n]++
	}
	return out
}

type eodWorld struct {
	*adWorld
	broker *eodBroker
}

func newEodWorld() *eodWorld {
	w := &eodWorld{adWorld: newAD(eodDue)}
	w.broker = &eodBroker{now: w.clk.Now, asked: map[int64]int{}}
	w.make = func(t *testing.T) []contracts.Job {
		t.Helper()
		a, _ := testApp(t, "")
		a.deps.newOptionEodWatch = optioneod.NewWithWatchSymbols
		f := jobFactory{d: a.deps, inst: storedInst{}, eod: storedEodWriter{}, clk: w.clk}.
			withList(listRowsOf(jobs.WatchEntry{Market: "US", Contract: broker.Contract{Symbol: "AAA", SecType: "STK",
				Exchange: "SMART", Currency: "USD", ConID: 1}})...)
		j, err := f.optionEod(w.broker)
		if err != nil {
			t.Fatal(err)
		}
		return []contracts.Job{j}
	}
	return w
}

func (w *eodWorld) stock() workitem.Item { return w.item("obs.option_eod", "AAA", opDay) }

// quarters advances the clock in steps of fifteen minutes, with the console turns after each.
func (w *eodWorld) quarters(t *testing.T, n int) {
	t.Helper()
	for range n {
		w.clk.Advance(15 * time.Minute)
		w.turn(t)
	}
}

// covers: A3
func TestOptionTopUpAsksOnlyUnansweredOnceClosePull(t *testing.T) {
	t.Parallel()
	t.Run("the second chunk fails both times", func(t *testing.T) {
		t.Parallel()
		w := newEodWorld()
		w.broker.option = func(call int) (bool, error) {
			if call == 2 || call == 4 { // of 104 contracts in calls of 50, 50 and 4, then the 50 again
				return false, pubDown{}
			}
			return false, nil
		}

		w.boot(t)
		w.quarters(t, 8)

		got := w.broker.times()
		if len(got) != 2 || got[1] != 54 || got[2] != 50 {
			t.Errorf("contracts by times asked %v, want the 54 answered once and the 50 others twice", got)
		}
		it := w.stock()
		if it.State != workitem.StateGivenUp || !strings.Contains(it.SourceReply, "缺 ") {
			t.Errorf("AAA is %q with reply %q, want given up saying how many are missing", it.State, it.SourceReply)
		}
	})
	t.Run("the retry of a partly failed run", func(t *testing.T) {
		t.Parallel()
		w := newEodWorld()
		w.broker.option = func(call int) (bool, error) {
			if call == 1 {
				w.clk.Advance(9 * time.Minute) // the budget of the run is spent
			}
			return false, nil
		}

		w.boot(t)
		if got := w.stock().State; got != workitem.StateRetry {
			t.Fatalf("AAA after the first run is %q, want retry", got)
		}
		w.quarters(t, 2)

		if got := w.broker.times(); len(got) != 1 || got[1] <= 50 {
			t.Errorf("contracts by times asked %v, want every contract once", got)
		}
		if got := w.stock().State; got != workitem.StateDone {
			t.Errorf("AAA is %q, want done", got)
		}
	})
}

// covers: A4
func TestOptionItemSettlesAfterWindowClosePull(t *testing.T) {
	t.Parallel()
	w := newEodWorld()
	w.broker.option = func(call int) (bool, error) {
		w.clk.Advance(9 * time.Minute) // the budget is spent, with the second chunk unasked
		return true, nil
	}

	w.clk.Advance(175 * time.Minute) // 20:55: the run ends after the close
	w.boot(t)
	w.quarters(t, 4)

	it := w.stock()
	if it.State != workitem.StateGivenUp || !strings.Contains(it.SourceReply, "缺 ") {
		t.Errorf("AAA is %q with reply %q, want given up saying how many are missing", it.State, it.SourceReply)
	}
}

// covers: A8
func TestOptionJobsNeverReachOldJudgementClosePull(t *testing.T) {
	t.Parallel()
	w := newEodWorld()
	w.old = &oldJudge{}
	w.broker.option = func(int) (bool, error) { return true, nil }

	w.boot(t)
	w.quarters(t, 8)
	w.boot(t)

	if marks, gaps := w.old.reads(); marks != 0 || gaps != 0 {
		t.Fatalf("the old judgement was read: marks %d times, gaps %d times", marks, gaps)
	}
	if got := w.stock().State; got != workitem.StateGivenUp {
		t.Fatalf("AAA is %q, want given up: the ledger judged nothing", got)
	}
}
