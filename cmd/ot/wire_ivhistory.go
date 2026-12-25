package main

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/compute/ivbar"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/ivhistory"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
)

// Design: docs/design/compute-stage2.md#8-iv-history-wire (Decision 11).

// jobIvHistory is the id of the iv_history job.
const jobIvHistory = "iv_history"

func init() {
	// One family per market of iv_history (market_instances.go); the instance after the first takes order 151.
	for i, m := range marketsOf(jobIvHistory) {
		registerJob(ivHistoryFamily(m, 150+i))
	}
}

// ivHistoryFamily is the family of the instance of market m.
func ivHistoryFamily(m shared.Market, order int) jobFamily {
	return jobFamily{
		id: m.ID, order: order,
		build: func(ctx context.Context, _ *app, jc *jobCtx) (contracts.Job, string, error) {
			h, reason := ivHistoryClient(ctx, jc), ""
			if h == nil {
				if !ivHistoryWaitsForBroker(jc) {
					return nil, "", nil
				}
				h, reason = unreachableHistory{}, reasonBrokerDown
			}
			j, err := jc.f.ivHistoryFor(h, jc.brk, m)
			return j, reason, err
		},
	}
}

// ivHistoryWaitsForBroker tells why there is no history client: true when only the broker is missing, so the job is
// held for the probe to build anew; false for a missing constructor, reading store or bar line.
func ivHistoryWaitsForBroker(jc *jobCtx) bool {
	if jc.f.d.newHistory == nil || jc.f.compute.Readings == nil {
		return false
	}
	return !jc.brokerUp || !jc.cfg.barsWired || jc.cfg.barsOff() == ""
}

// ivHistoryClient is the history client the job gets, or nil when there is none. It is the client that
// bars_refresh and fx_refresh hold (one dial for the three jobs); when their step did not run it is dialled here,
// and closed through the closer set. With the broker down, or a bar line that left bars_refresh on its stand-in
// client, or without the history constructor or the reading store, there is none.
func ivHistoryClient(ctx context.Context, jc *jobCtx) broker.HistoryClient {
	f := jc.f
	if f.d.newHistory == nil || f.compute.Readings == nil || !jc.brokerUp {
		return nil
	}
	if f.hist != nil {
		if _, stub := f.hist.(unreachableHistory); stub {
			return nil
		}
		return f.hist
	}
	c, err := f.d.newHistory(ctx, jc.cfg.socketPath, broker.Options{})
	if err != nil {
		return nil
	}
	jc.extra.addCloser(c)
	return c
}

// ivHistory builds iv_history over the history client, the reading store opened for compute_figures and the
// options names of the stored list; the close of a bar becomes the stored text through the ivbar package.
func (f jobFactory) ivHistory(h broker.HistoryClient, b broker.Broker) (contracts.Job, error) {
	return f.ivHistoryFor(h, b, shared.Market{})
}

// ivHistoryFor is ivHistory as the instance of market m (market_instances.go); a zero m is the job of every market.
func (f jobFactory) ivHistoryFor(h broker.HistoryClient, b broker.Broker, m shared.Market) (contracts.Job, error) {
	return f.listed(groupOptions, func(entries []jobs.WatchEntry) (contracts.Job, error) {
		entries = withIndexSubjects(entries)
		j, err := ivhistory.New(ivHistoryResolving(h, b), f.compute.Readings, f.compute.Readings, entries, ivbar.FromClose, f.clk)
		if err != nil {
			return nil, fmt.Errorf("build iv_history job failed: %w", err)
		}
		return forMarket(f.d.withIvHistoryMarket, j, m)
	})
}

// indexSubjects are the ETFs and indexes iv_history collects besides the stored list: they are no rows of
// settings.underlying (it allows stock and etf only) and no other job reads them as the option list. N225 is
// collected by the Tokyo instance (iv_history_jp).
var indexSubjects = []jobs.WatchEntry{
	etfSubject("SPY"), etfSubject("QQQ"), etfSubject("IWM"), etfSubject("DIA"),
	indexSubject("SPX", "CBOE", "USD", "US"), indexSubject("XSP", "CBOE", "USD", "US"),
	indexSubject("NDX", "NASDAQ", "USD", "US"), indexSubject("RUT", "RUSSELL", "USD", "US"),
	indexSubject("DJX", "CBOE", "USD", "US"), indexSubject("N225", "OSE.JPN", "JPY", "JP"),
}

func etfSubject(symbol string) jobs.WatchEntry {
	sec, _ := instrumentclass.SecTypeOfKind(string(instrumentclass.KindETF)) // a known kind has no error
	return jobs.WatchEntry{Market: "US", Contract: broker.Contract{SecType: sec, Symbol: symbol, Exchange: "SMART", Currency: "USD"}}
}

func indexSubject(symbol, exchange, currency, market string) jobs.WatchEntry {
	sec, _ := instrumentclass.SecTypeOfKind(string(instrumentclass.KindIndex)) // a known kind has no error
	return jobs.WatchEntry{Market: market, Contract: broker.Contract{SecType: sec, Symbol: symbol, Exchange: exchange, Currency: currency}}
}

// withIndexSubjects is entries plus the subjects of indexSubjects whose symbol the list does not hold already.
func withIndexSubjects(entries []jobs.WatchEntry) []jobs.WatchEntry {
	out := slices.Clone(entries)
	for _, e := range indexSubjects {
		if !slices.ContainsFunc(out, func(x jobs.WatchEntry) bool { return x.Contract.Symbol == e.Contract.Symbol }) {
			out = append(out, e)
		}
	}
	return out
}

// resolvingHistory gives a query whose contract has no con_id the one the broker names, as bars_refresh does:
// one ResolveContract per contract for the life of the client. pyside refuses a bar query without a con_id.
type resolvingHistory struct {
	h   broker.HistoryClient
	b   broker.Broker
	mu  sync.Mutex
	ids map[broker.Contract]int64
}

func ivHistoryResolving(h broker.HistoryClient, b broker.Broker) broker.HistoryClient {
	return &resolvingHistory{h: h, b: b, ids: map[broker.Contract]int64{}}
}

// notListedError is the Permanent answer for a contract the broker does not list.
type notListedError struct{ symbol string }

func (e notListedError) Error() string           { return "iv_history: " + e.symbol + " is not listed" }
func (notListedError) Kind() contracts.ErrorKind { return contracts.Permanent }

// DataFact marks the answer as a confirmed data fact: the broker does not list the contract.
func (notListedError) DataFact() bool { return true }

// Bars reads the bars of q, with the con_id of its contract resolved when it has none.
func (r *resolvingHistory) Bars(ctx context.Context, q broker.BarQuery) ([]broker.Bar, error) {
	if q.Contract.ConID == 0 {
		id, err := r.conID(ctx, q.Contract)
		if err != nil {
			return nil, err
		}
		q.Contract.ConID = id
	}
	return r.h.Bars(ctx, q)
}

// Close closes the wrapped client only.
func (r *resolvingHistory) Close() error { return r.h.Close() }

func (r *resolvingHistory) conID(ctx context.Context, c broker.Contract) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if id, ok := r.ids[c]; ok {
		return id, nil
	}
	got, err := r.b.ResolveContract(ctx, c)
	if err != nil {
		return 0, err
	}
	if !got.Listed || got.Contract.ConID == 0 {
		return 0, notListedError{symbol: c.Symbol}
	}
	r.ids[c] = got.Contract.ConID
	return got.Contract.ConID, nil
}
