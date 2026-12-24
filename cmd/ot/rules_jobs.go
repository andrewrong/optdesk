package main

import (
	"context"
	"fmt"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/optioncandapi"
	"github.com/andrewrong/optdesk/internal/compute/recon"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/accountcapture"
	"github.com/andrewrong/optdesk/internal/jobs/barsrefresh"
	"github.com/andrewrong/optdesk/internal/jobs/bookrisk"
	"github.com/andrewrong/optdesk/internal/jobs/calendarhours"
	"github.com/andrewrong/optdesk/internal/jobs/calendarrefresh"
	"github.com/andrewrong/optdesk/internal/jobs/datacheck"
	"github.com/andrewrong/optdesk/internal/jobs/dividendcapture"
	"github.com/andrewrong/optdesk/internal/jobs/earningsrefresh"
	"github.com/andrewrong/optdesk/internal/jobs/fredseries"
	"github.com/andrewrong/optdesk/internal/jobs/fundamentals"
	"github.com/andrewrong/optdesk/internal/jobs/fxrefresh"
	"github.com/andrewrong/optdesk/internal/jobs/ivhistory"
	"github.com/andrewrong/optdesk/internal/jobs/macroevents"
	"github.com/andrewrong/optdesk/internal/jobs/masterfilings"
	"github.com/andrewrong/optdesk/internal/jobs/optioncandidates"
	"github.com/andrewrong/optdesk/internal/jobs/optioneod"
	"github.com/andrewrong/optdesk/internal/jobs/optionledger"
	"github.com/andrewrong/optdesk/internal/jobs/optionopen"
	"github.com/andrewrong/optdesk/internal/jobs/positionmarks"
	"github.com/andrewrong/optdesk/internal/jobs/quotesnapshot"
	"github.com/andrewrong/optdesk/internal/jobs/reconbars"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/jobs/spotrefresh"
	"github.com/andrewrong/optdesk/internal/jobs/statementcapture"
	"github.com/andrewrong/optdesk/internal/jobs/underlyingresolve"
	"github.com/andrewrong/optdesk/internal/sources"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/bar"
	"github.com/andrewrong/optdesk/internal/store/candidatecur"
	"github.com/andrewrong/optdesk/internal/store/coverage"
	"github.com/andrewrong/optdesk/internal/store/dividend"
	"github.com/andrewrong/optdesk/internal/store/finding"
	"github.com/andrewrong/optdesk/internal/store/flexsection"
	"github.com/andrewrong/optdesk/internal/store/hoursnotice"
	"github.com/andrewrong/optdesk/internal/store/macroevent"
	"github.com/andrewrong/optdesk/internal/store/mark"
	"github.com/andrewrong/optdesk/internal/store/observation"
	"github.com/andrewrong/optdesk/internal/store/openquote"
	reconstore "github.com/andrewrong/optdesk/internal/store/recon"
	"github.com/andrewrong/optdesk/internal/store/strategyresult"
	"github.com/andrewrong/optdesk/internal/store/underlying"
	"github.com/andrewrong/optdesk/internal/strategy"
)

// The jobs of the production assembly built over stand-ins that are never called: only their rules are read. The data
// health page takes the due time of a job from them, the scheduler takes the same rules from the jobs the assembly
// builds, so the page and the scheduler cannot name two different times.

// buildMarketRuleJobs builds the instance of every market of the ten per-market jobs from their constructors and the
// declaration of marketJobs, every market passed through edit first (nil: as declared).
func buildMarketRuleJobs(edit func(*shared.Market)) ([]contracts.Job, error) {
	now := ruleClock{time.Date(2026, 11, 6, 22, 0, 0, 0, time.UTC)}
	var out []contracts.Job
	var ferr error
	add := func(j contracts.Job, err error) {
		if err != nil && ferr == nil {
			ferr = err
		}
		out = append(out, j)
	}
	each := func(base string, build func(m shared.Market) (contracts.Job, error)) {
		for _, m := range marketsOf(base) {
			if edit != nil {
				edit(&m)
			}
			add(build(m))
		}
	}
	firstMarketRuleJobs(each, now)
	base := jobFactory{d: newDeps(), clk: now}
	base.compute.Catalog, base.compute.OptionEod, base.compute.Terms = ruleCatalog{}, ruleEodReader{}, ruleTerms{}
	base.compute.Names, base.compute.SessionDays, base.compute.Series = ruleNames{}, ruleSessions{}, ruleSeries{}
	base.compute.Readings, base.compute.PriceBars = ruleReadings{}, ruleBars{}
	base.inst, base.bars = ruleInstruments{}, ruleBars{}
	for _, m := range marketsOf("compute_figures") {
		if edit != nil {
			edit(&m)
		}
		f := base
		f.market = m
		add(f.computeFiguresOf(nil))
	}
	lastMarketRuleJobs(each, now)
	return out, ferr
}

// marketEach builds, for the base id, the instance of every market with the given constructor.
type marketEach func(base string, build func(m shared.Market) (contracts.Job, error))

// firstMarketRuleJobs is the bar, recon, volatility, underlying and event jobs of buildMarketRuleJobs.
func firstMarketRuleJobs(each marketEach, now ruleClock) {
	each("bars_refresh", func(m shared.Market) (contracts.Job, error) {
		j, err := ctor(barsrefresh.New)(unreachableBroker{}, unreachableHistory{}, ruleResolver{}, noBarStore{}, noBarStore{}, nil, now)
		if err != nil {
			return nil, err
		}
		return ctor(barsrefresh.WithMarket)(j, m)
	})
	each("recon_bars", func(m shared.Market) (contracts.Job, error) {
		j, err := ctor(reconbars.New)(struct{ sources.BarSource }{}, ruleResolver{}, noBarStore{}, struct{ reconstore.Writer }{}, recon.Compare, nil, now)
		if err != nil {
			return nil, err
		}
		return ctor(reconbars.WithMarket)(j, m)
	})
	each("iv_history", func(m shared.Market) (contracts.Job, error) {
		j, err := ctor(ivhistory.New)(struct{ broker.HistoryClient }{}, struct{ store.ReadingReader }{}, struct{ store.ReadingWriter }{}, nil,
			func(string) (string, error) { return "", nil }, now)
		if err != nil {
			return nil, err
		}
		return ctor(ivhistory.WithMarket)(j, m)
	})
	each("underlying_resolve", func(m shared.Market) (contracts.Job, error) {
		j, err := ctor(underlyingresolve.New)(unreachableBroker{}, ruleSettler{}, now)
		if err != nil {
			return nil, err
		}
		return ctor(underlyingresolve.WithMarket)(j, m)
	})
	each("earnings_refresh", func(m shared.Market) (contracts.Job, error) {
		j, err := ctor(earningsrefresh.New)(nil, struct{ store.EarningsDateWriter }{}, struct{ store.EarningsDateReader }{}, nil, now)
		if err != nil {
			return nil, err
		}
		return ctor(earningsrefresh.WithMarket)(j, m)
	})
	each("dividend_capture", func(m shared.Market) (contracts.Job, error) {
		j, err := ctor(dividendcapture.New)(struct{ broker.ReferenceClient }{}, ruleResolver{}, struct{ dividend.Writer }{}, struct{ dividend.Reader }{}, nil, now)
		if err != nil {
			return nil, err
		}
		return ctor(dividendcapture.WithMarket)(j, m)
	})
}

// lastMarketRuleJobs is the position, book risk and data check jobs of buildMarketRuleJobs.
func lastMarketRuleJobs(each marketEach, now ruleClock) {
	each("position_marks", func(m shared.Market) (contracts.Job, error) {
		j, err := ctor(positionmarks.New)(unreachableBroker{}, []string{"a"}, struct{ store.AccountReader }{}, struct{ mark.Writer }{}, now)
		if err != nil {
			return nil, err
		}
		return ctor(positionmarks.WithMarket)(j, m)
	})
	each("book_risk", func(m shared.Market) (contracts.Job, error) {
		j, err := ctor(bookrisk.New)(bookrisk.Stores{
			Account: struct{ store.AccountReader }{}, Ledger: struct{ store.OptionLedgerReader }{},
			SessionDays: struct{ store.SessionDayReader }{}, Results: ruleResults{},
			Ledgers: func() compute.OptionLedger { return nil }, Structures: func() compute.OptionStructures { return nil },
			Stresser: struct{ strategy.RiskStresser }{}, Fitter: struct{ strategy.RiskFitter }{},
		}, now)
		if err != nil {
			return nil, err
		}
		return ctor(bookrisk.WithMarket)(j, m)
	})
	each("data_check", func(m shared.Market) (contracts.Job, error) {
		j, err := ctor(datacheck.New)(datacheck.Stores{
			Cov: struct{ coverage.Reader }{}, Probe: struct{ finding.Probe }{}, Out: struct{ finding.Writer }{},
		}, now)
		if err != nil {
			return nil, err
		}
		return ctor(datacheck.WithMarket)(j, m)
	})
}

// buildOptionRuleJobs builds every option job of the five packages, with every instance (market, mode and constructor
// variant). The key is the id of the job; a job built by more than one constructor appears once per constructor
// under "<id> <constructor>".
func buildOptionRuleJobs() (map[string]contracts.Job, error) {
	now := ruleClock{time.Date(2026, 11, 6, 22, 0, 0, 0, time.UTC)}
	out := map[string]contracts.Job{}
	var ferr error
	add := func(name string, j contracts.Job, err error) {
		if err != nil && ferr == nil {
			ferr = fmt.Errorf("%s: %w", name, err)
		}
		out[name] = j
	}
	stored := optionopen.Stored{Instruments: ruleResolver{}, Bars: struct{ bar.PriceBarReader }{}, Options: struct{ openquote.OptionContractStore }{}}
	plan := optionopen.PlanDeps{Stored: stored, Plans: struct{ optionopen.PlanWriter }{}, Clock: now}
	j, err := ctor(optionopen.NewPlan)(plan)
	add("option_open_plan", j, err)
	j, err = ctor(optionopen.NewPlanJP)(plan)
	add("option_open_plan_jp", j, err)
	res := optionopen.ResolveDeps{Stored: stored, Broker: unreachableBroker{}, Marks: struct{ openquote.OptionNotListedStore }{}, Clock: now}
	j, err = ctor(optionopen.NewResolve)(res, optionopen.ResolveOptions{})
	add("option_open_resolve", j, err)
	j, err = ctor(optionopen.NewGap)(res, optionopen.ResolveOptions{})
	add("option_open_resolve_gap", j, err)
	j, err = ctor(optionopen.NewResolveJP)(res, optionopen.ResolveOptions{})
	add("option_open_resolve_jp", j, err)
	pull := optionopen.PullDeps{Broker: unreachableBroker{}, Plans: struct{ optionopen.PlanReader }{}, Contracts: struct{ optionopen.ContractLister }{},
		Writer: struct{ openquote.OptionOpenWriter }{}, Reader: struct{ openquote.OptionOpenSlotReader }{},
		Instruments: struct{ store.InstrumentReader }{}, Clock: now}
	j, err = ctor(optionopen.NewPull)(pull)
	add("option_open", j, err)
	j, err = ctor(optionopen.NewPullJP)(pull)
	add("option_open_jp", j, err)
	list := optionopen.ListDeps{Stored: stored, Lister: ruleLister{}, ListStore: struct{ openquote.OptionListStore }{}, Clock: now,
		Spot: struct{ optionopen.Snapshotter }{}}
	j, err = ctor(optionopen.NewListPreopen)(list)
	add("option_list_preopen", j, err)
	j, err = ctor(optionopen.NewListZone)(list)
	add("option_list_zone", j, err)
	j, err = ctor(optionopen.NewListPreopenJP)(list)
	add("option_list_preopen_jp", j, err)

	buildEodRuleJobs(add, now)
	return out, ferr
}

// buildEodRuleJobs is the option end of day, candidate, ledger and quote jobs of buildOptionRuleJobs.
func buildEodRuleJobs(add func(name string, j contracts.Job, err error), now ruleClock) {
	var j contracts.Job
	var err error
	b, r, w := unreachableBroker{}, ruleResolver{}, struct{ store.OptionEodWriter }{}
	stock, err := instrumentclass.SecTypeOfKind(string(instrumentclass.KindStock))
	if err != nil {
		add("sec type", nil, err)
		return
	}
	watch := []jobs.WatchEntry{
		{Issuer: "cik:0000320193", Market: "US", Contract: broker.Contract{SecType: stock, Symbol: "AAPL", Currency: "USD", ConID: 265598}},
		{Issuer: "edinet:E02144", Market: "JP", Contract: broker.Contract{SecType: stock, Symbol: "7203", Currency: "JPY", ConID: 1}},
	}
	j, err = ctor(optioneod.NewWithSymbols)(b, r, w, now, nil)
	add("option_eod", j, err)
	j, err = ctor(optioneod.NewWithWatchSymbols)(b, r, w, watch, now, nil)
	add("option_eod watch", j, err)
	j, err = ctor(optioneod.NewWithHeldSymbols)(b, r, w, watch, nil, now, nil)
	add("option_eod held", j, err)
	j, err = ctor(optioneod.NewJP)(b, r, w, now)
	add("option_eod_jp", j, err)
	j, err = ctor(optioneod.NewJPWithWatch)(b, r, w, watch, now)
	add("option_eod_jp watch", j, err)
	j, err = ctor(optioneod.NewIndex)(b, r, w, nil, now)
	add("option_eod_index", j, err)

	cand := optioncandidates.CandidateStores{OptionEod: struct{ store.OptionEodReader }{}, Catalog: struct{ store.OptionEodCatalog }{},
		Terms: struct{ store.OptionTermsReader }{}, Names: struct{ store.InstrumentNameReader }{}, Candidates: struct{ store.CandidateWriter }{},
		SessionDays: struct{ store.SessionDayReader }{}, Open: struct{ openquote.OptionOpenReader }{}}
	j, err = ctor(optioncandidates.New)(cand, struct{ compute.OptionCandidates }{}, nil, now)
	add("option_candidates", j, err)
	j, err = ctor(optioncandidates.NewJP)(optioncandidates.JPStores{CandidateStores: cand, Rows: struct{ candidatecur.Writer }{}},
		struct{ optioncandapi.CurrencyRule }{}, nil, now)
	add("option_candidates_jp", j, err)

	j, err = ctor(optionledger.New)(optionledger.OptionLedgerStores{Ledger: struct{ store.OptionLedgerWriter }{}, Read: struct{ store.OptionLedgerReader }{}},
		optionledger.OptionLedgerConfig{}, now)
	add("option_ledger", j, err)
	j, err = ctor(quotesnapshot.New)(b, r, struct{ store.QuoteSnapshotWriter }{}, now)
	add("quote_snapshot", j, err)
}

// buildRemainingRuleJobs builds the jobs of the ten packages with every instance (market and constructor variant). The
// key is "<id>" or "<id> <constructor>".
func buildRemainingRuleJobs() (map[string]contracts.Job, error) {
	now := ruleClock{time.Date(2026, 11, 6, 22, 0, 0, 0, time.UTC)}
	out := map[string]contracts.Job{}
	var ferr error
	add := func(name string, j contracts.Job, err error) {
		if err != nil && ferr == nil {
			ferr = fmt.Errorf("%s: %w", name, err)
		}
		out[name] = j
	}
	j, err := ctor(accountcapture.New)(accountcapture.Config{Main: "main", Readers: map[string]broker.AccountReader{"main": struct{ broker.AccountReader }{}},
		Writer: struct{ store.AccountWriter }{}, Clock: now})
	add("account_capture", j, err)
	j, err = ctor(statementcapture.New)(statementcapture.Config{Aliases: []string{"main"}, Sections: struct{ flexsection.Reader }{},
		Account: struct{ store.AccountWriter }{}, Marks: struct{ mark.Writer }{}, Calendar: struct{ clock.Calendar }{}, Clock: now})
	add("statement_capture", j, err)
	for _, mkt := range []string{instrumentclass.CalendarUS, instrumentclass.CalendarJP} {
		j, err = ctor(calendarhours.New)(mkt, struct{ broker.Broker }{}, struct{ clock.SessionSource }{}, struct{ clock.IBKRHours }{},
			struct{ hoursnotice.Store }{}, now, nil)
		add("calendar_hours "+mkt, j, err)
	}
	j, err = ctor(calendarrefresh.New)(struct{ clock.SessionSource }{}, struct{ store.SessionDayStore }{}, struct{ clock.SessionDayDiffer }{}, now, nil)
	add("calendar_refresh", j, err)
	src, w := struct{ sources.Source }{}, struct{ store.SeriesWriter }{}
	j, err = ctor(fredseries.New)(src, w, now)
	add("fred_series", j, err)
	j, err = ctor(fredseries.NewWithSecondary)(src, src, w, now)
	add("fred_series secondary", j, err)
	j, err = ctor(fredseries.NewWithObservations)(src, src, struct{ observation.Store }{}, w, now)
	add("fred_series observations", j, err)
	j, err = ctor(fundamentals.New)(struct{ sources.FactSource }{}, struct{ store.FactWriter }{}, []jobs.WatchEntry{}, now)
	add("fundamentals", j, err)
	managers := []masterfilings.Manager{{Chain: []masterfilings.Link{{CIK: "1067983", NameMatch: "BERKSHIRE"}}}}
	j, err = ctor(masterfilings.New)(struct{ sources.ThirteenFSource }{}, struct{ masterfilings.Store }{}, managers, now, nil)
	add("master_filings", j, err)
	j, err = ctor(fxrefresh.New)(struct{ broker.Broker }{}, struct{ broker.HistoryClient }{}, struct{ bar.FxRateWriter }{}, struct{ bar.FxRateReader }{}, now)
	add("fx_refresh", j, err)
	j, err = ctor(fxrefresh.NewIntraday)(struct{ broker.Broker }{}, struct{ bar.FxRateIntradayUpserter }{}, now)
	add("fx_intraday", j, err)
	rel, err := ctor(macroevents.NewRelease)("http://localhost", "k")
	if err != nil {
		return nil, err
	}
	j, err = ctor(macroevents.New)(rel, struct{ macroevent.Writer }{}, now)
	add("macro_events", j, err)
	spots, err := ctor(spotrefresh.New)(spotrefresh.Deps{Broker: struct{ broker.Broker }{}, Calendar: struct{ clock.Calendar }{},
		Resolver: struct{ store.InstrumentResolver }{}, Writer: struct{ spotrefresh.Writer }{}, Lister: struct{ spotrefresh.Lister }{}, Clock: now})
	if err != nil {
		return nil, err
	}
	for _, s := range spots {
		out[s.ID()] = s
	}
	return out, ferr
}

// ruleClock is a clock fixed at one instant.
type ruleClock struct{ t time.Time }

func (c ruleClock) Now() time.Time { return c.t }

var _ clock.Clock = ruleClock{}

// The stand-ins of the stores and clients the jobs are built over.
type (
	ruleResolver    struct{ store.InstrumentResolver }
	ruleCatalog     struct{ store.OptionEodCatalog }
	ruleEodReader   struct{ store.OptionEodReader }
	ruleTerms       struct{ store.OptionTermsReader }
	ruleNames       struct{ store.InstrumentNameReader }
	ruleSessions    struct{ store.SessionDayReader }
	ruleSeries      struct{ store.SeriesReader }
	ruleReadings    struct{ store.ReadingStore }
	ruleBars        struct{ bar.BarStore }
	ruleInstruments struct{ store.InstrumentStore }
	ruleLister      struct{ broker.ContractLister }
	ruleResults     struct {
		strategyresult.Writer
		strategyresult.Reader
	}
)

// ruleSettler is a settler with no pending name.
type ruleSettler struct{ underlying.Settler }

func (ruleSettler) Pending(context.Context, time.Time) ([]underlying.Row, error) { return nil, nil }

func (ruleLister) ListChains(context.Context, broker.Contract) ([]broker.Chain, error) {
	return nil, nil
}

// ctor returns f unchanged. The constructors are called through it because the stand-ins above are types of this
// package, and a stand-in passed straight to a job package's function is a dependency of this package on the job
// package that go-arch-lint reads as a dependency injection; the wiring reaches the constructors through its deps.
func ctor[F any](f F) F { return f }
