package main

import (
	"context"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/optioncandapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/optioncandidates"
	"github.com/andrewrong/optdesk/internal/jobs/optioneod"
	"github.com/andrewrong/optdesk/internal/jobs/optionledger"
	"github.com/andrewrong/optdesk/internal/jobs/optionopen"
	"github.com/andrewrong/optdesk/internal/jobs/quotesnapshot"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/bar"
	"github.com/andrewrong/optdesk/internal/store/candidatecur"
	"github.com/andrewrong/optdesk/internal/store/openquote"
)

// chainsLister is a contract lister that also lists chains; it is never called.
type chainsLister struct{ broker.ContractLister }

func (chainsLister) ListChains(context.Context, broker.Contract) ([]broker.Chain, error) {
	return nil, nil
}

// optionRuleJobs builds every option job of the five packages, with every instance (market, mode and constructor
// variant), over stand-ins that are never called: only the rules of the jobs are read. The key is the id of the job;
// a job built by more than one constructor appears once per constructor under "<id> <constructor>".
func optionRuleJobs(t *testing.T) map[string]contracts.Job {
	t.Helper()
	now := fakeClock{time.Date(2026, 11, 6, 22, 0, 0, 0, time.UTC)}
	out := map[string]contracts.Job{}
	add := func(name string, j contracts.Job, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		out[name] = j
	}
	stored := optionopen.Stored{Instruments: noResolver{}, Bars: struct{ bar.PriceBarReader }{}, Options: struct{ openquote.OptionContractStore }{}}
	plan := optionopen.PlanDeps{Stored: stored, Plans: struct{ optionopen.PlanWriter }{}, Clock: now}
	j, err := optionopen.NewPlan(plan)
	add("option_open_plan", j, err)
	j, err = optionopen.NewPlanJP(plan)
	add("option_open_plan_jp", j, err)
	res := optionopen.ResolveDeps{Stored: stored, Broker: unreachableBroker{}, Marks: struct{ openquote.OptionNotListedStore }{}, Clock: now}
	j, err = optionopen.NewResolve(res, optionopen.ResolveOptions{})
	add("option_open_resolve", j, err)
	j, err = optionopen.NewGap(res, optionopen.ResolveOptions{})
	add("option_open_resolve_gap", j, err)
	j, err = optionopen.NewResolveJP(res, optionopen.ResolveOptions{})
	add("option_open_resolve_jp", j, err)
	pull := optionopen.PullDeps{Broker: unreachableBroker{}, Plans: struct{ optionopen.PlanReader }{}, Contracts: struct{ optionopen.ContractLister }{},
		Writer: struct{ openquote.OptionOpenWriter }{}, Reader: struct{ openquote.OptionOpenSlotReader }{},
		Instruments: struct{ store.InstrumentReader }{}, Clock: now}
	j, err = optionopen.NewPull(pull)
	add("option_open", j, err)
	j, err = optionopen.NewPullJP(pull)
	add("option_open_jp", j, err)
	list := optionopen.ListDeps{Stored: stored, Lister: chainsLister{}, ListStore: struct{ openquote.OptionListStore }{}, Clock: now,
		Spot: struct{ optionopen.Snapshotter }{}}
	j, err = optionopen.NewListPreopen(list)
	add("option_list_preopen", j, err)
	j, err = optionopen.NewListZone(list)
	add("option_list_zone", j, err)
	j, err = optionopen.NewListPreopenJP(list)
	add("option_list_preopen_jp", j, err)

	b, r, w := unreachableBroker{}, noResolver{}, struct{ store.OptionEodWriter }{}
	watch := []jobs.WatchEntry{
		{Issuer: "cik:0000320193", Market: "US", Contract: broker.Contract{SecType: "STK", Symbol: "AAPL", Currency: "USD", ConID: 265598}},
		{Issuer: "edinet:E02144", Market: "JP", Contract: broker.Contract{SecType: "STK", Symbol: "7203", Currency: "JPY", ConID: 1}},
	}
	j, err = optioneod.NewWithSymbols(b, r, w, now, nil)
	add("option_eod", j, err)
	j, err = optioneod.NewWithWatchSymbols(b, r, w, watch, now, nil)
	add("option_eod watch", j, err)
	j, err = optioneod.NewWithHeldSymbols(b, r, w, watch, nil, now, nil)
	add("option_eod held", j, err)
	j, err = optioneod.NewJP(b, r, w, now)
	add("option_eod_jp", j, err)
	j, err = optioneod.NewJPWithWatch(b, r, w, watch, now)
	add("option_eod_jp watch", j, err)
	j, err = optioneod.NewIndex(b, r, w, nil, now)
	add("option_eod_index", j, err)

	cand := optioncandidates.CandidateStores{OptionEod: struct{ store.OptionEodReader }{}, Catalog: struct{ store.OptionEodCatalog }{},
		Terms: struct{ store.OptionTermsReader }{}, Names: struct{ store.InstrumentNameReader }{}, Candidates: struct{ store.CandidateWriter }{},
		SessionDays: struct{ store.SessionDayReader }{}, Open: struct{ openquote.OptionOpenReader }{}}
	j, err = optioncandidates.New(cand, struct{ compute.OptionCandidates }{}, nil, now)
	add("option_candidates", j, err)
	j, err = optioncandidates.NewJP(optioncandidates.JPStores{CandidateStores: cand, Rows: struct{ candidatecur.Writer }{}},
		struct{ optioncandapi.CurrencyRule }{}, nil, now)
	add("option_candidates_jp", j, err)

	j, err = optionledger.New(optionledger.OptionLedgerStores{Ledger: struct{ store.OptionLedgerWriter }{}, Read: struct{ store.OptionLedgerReader }{}},
		optionledger.OptionLedgerConfig{}, now)
	add("option_ledger", j, err)
	j, err = quotesnapshot.New(b, r, struct{ store.QuoteSnapshotWriter }{}, now)
	add("quote_snapshot", j, err)
	return out
}
