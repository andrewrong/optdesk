package main

import (
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/recon"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/barsrefresh"
	"github.com/andrewrong/optdesk/internal/jobs/bookrisk"
	"github.com/andrewrong/optdesk/internal/jobs/datacheck"
	"github.com/andrewrong/optdesk/internal/jobs/dividendcapture"
	"github.com/andrewrong/optdesk/internal/jobs/earningsrefresh"
	"github.com/andrewrong/optdesk/internal/jobs/ivhistory"
	"github.com/andrewrong/optdesk/internal/jobs/positionmarks"
	"github.com/andrewrong/optdesk/internal/jobs/reconbars"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/jobs/underlyingresolve"
	"github.com/andrewrong/optdesk/internal/sources"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/coverage"
	"github.com/andrewrong/optdesk/internal/store/dividend"
	"github.com/andrewrong/optdesk/internal/store/finding"
	"github.com/andrewrong/optdesk/internal/store/mark"
	reconstore "github.com/andrewrong/optdesk/internal/store/recon"
	"github.com/andrewrong/optdesk/internal/store/strategyresult"
	"github.com/andrewrong/optdesk/internal/strategy"
)

// marketRuleJobs builds the instance of every market of the ten per-market jobs from their constructors and the
// declaration of marketJobs, over stand-ins that are never called: only the rules of the jobs are read.
func marketRuleJobs(t *testing.T) []contracts.Job { return marketRuleJobsWith(t, nil) }

// marketRuleJobsWith is marketRuleJobs with every market passed through edit first (nil: as declared).
func marketRuleJobsWith(t *testing.T, edit func(*shared.Market)) []contracts.Job {
	t.Helper()
	now := fakeClock{time.Date(2026, 11, 6, 22, 0, 0, 0, time.UTC)}
	var out []contracts.Job
	add := func(j contracts.Job, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, j)
	}
	each := func(base string, build func(m shared.Market) (contracts.Job, error)) {
		t.Helper()
		for _, m := range marketsOf(base) {
			if edit != nil {
				edit(&m)
			}
			add(build(m))
		}
	}
	each("bars_refresh", func(m shared.Market) (contracts.Job, error) {
		j, err := barsrefresh.New(unreachableBroker{}, unreachableHistory{}, noResolver{}, noBarStore{}, noBarStore{}, nil, now)
		if err != nil {
			return nil, err
		}
		return barsrefresh.WithMarket(j, m)
	})
	each("recon_bars", func(m shared.Market) (contracts.Job, error) {
		j, err := reconbars.New(struct{ sources.BarSource }{}, noResolver{}, noBarStore{}, struct{ reconstore.Writer }{}, recon.Compare, nil, now)
		if err != nil {
			return nil, err
		}
		return reconbars.WithMarket(j, m)
	})
	each("iv_history", func(m shared.Market) (contracts.Job, error) {
		j, err := ivhistory.New(struct{ broker.HistoryClient }{}, struct{ store.ReadingReader }{}, struct{ store.ReadingWriter }{}, nil,
			func(string) (string, error) { return "", nil }, now)
		if err != nil {
			return nil, err
		}
		return ivhistory.WithMarket(j, m)
	})
	each("underlying_resolve", func(m shared.Market) (contracts.Job, error) {
		j, err := underlyingresolve.New(unreachableBroker{}, pendingSettler{}, now)
		if err != nil {
			return nil, err
		}
		return underlyingresolve.WithMarket(j, m)
	})
	each("earnings_refresh", func(m shared.Market) (contracts.Job, error) {
		j, err := earningsrefresh.New(nil, struct{ store.EarningsDateWriter }{}, struct{ store.EarningsDateReader }{}, nil, now)
		if err != nil {
			return nil, err
		}
		return earningsrefresh.WithMarket(j, m)
	})
	each("dividend_capture", func(m shared.Market) (contracts.Job, error) {
		j, err := dividendcapture.New(struct{ broker.ReferenceClient }{}, noResolver{}, struct{ dividend.Writer }{}, struct{ dividend.Reader }{}, nil, now)
		if err != nil {
			return nil, err
		}
		return dividendcapture.WithMarket(j, m)
	})
	base := jobFactory{d: newDeps()}.withList(oneUSRow(), oneJPRow())
	base.compute.Catalog, base.compute.OptionEod, base.compute.Terms = ikComputeCatalog{}, ikEodReader{}, ikTerms{}
	base.compute.Names, base.compute.SessionDays, base.compute.Series = ikNames{}, ikSessions{}, ikSeries{}
	base.compute.Readings, base.compute.PriceBars = ikReadings{}, ikBars{}
	base.inst, base.bars = ikInstruments{}, ikBars{}
	for _, m := range marketsOf("compute_figures") {
		if edit != nil {
			edit(&m)
		}
		f := base
		f.market = m
		add(f.computeFigures())
	}
	each("position_marks", func(m shared.Market) (contracts.Job, error) {
		j, err := positionmarks.New(unreachableBroker{}, []string{"a"}, struct{ store.AccountReader }{}, struct{ mark.Writer }{}, now)
		if err != nil {
			return nil, err
		}
		return positionmarks.WithMarket(j, m)
	})
	each("book_risk", func(m shared.Market) (contracts.Job, error) {
		j, err := bookrisk.New(bookrisk.Stores{
			Account: struct{ store.AccountReader }{}, Ledger: struct{ store.OptionLedgerReader }{},
			SessionDays: struct{ store.SessionDayReader }{}, Results: noResults{},
			Ledgers: func() compute.OptionLedger { return nil }, Structures: func() compute.OptionStructures { return nil },
			Stresser: struct{ strategy.RiskStresser }{}, Fitter: struct{ strategy.RiskFitter }{},
		}, now)
		if err != nil {
			return nil, err
		}
		return bookrisk.WithMarket(j, m)
	})
	each("data_check", func(m shared.Market) (contracts.Job, error) {
		j, err := datacheck.New(datacheck.Stores{
			Cov: struct{ coverage.Reader }{}, Probe: struct{ finding.Probe }{}, Out: struct{ finding.Writer }{},
		}, now)
		if err != nil {
			return nil, err
		}
		return datacheck.WithMarket(j, m)
	})
	return out
}

// noResults is a result store that is never called.
type noResults struct {
	strategyresult.Writer
	strategyresult.Reader
}
