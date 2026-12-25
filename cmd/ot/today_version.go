package main

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/compute/companydataapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/market_state_page"
	"github.com/andrewrong/optdesk/internal/pages/valuation_page"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/bar"
	"github.com/andrewrong/optdesk/internal/store/dividend"
	"github.com/andrewrong/optdesk/internal/store/macroevent"
	"github.com/andrewrong/optdesk/internal/store/underlying"
	"github.com/andrewrong/optdesk/internal/store/valuation"
	"github.com/andrewrong/optdesk/internal/store/vol"
)

// The page today_page is served with the version mechanism of candidates_version.go: every read of a build is
// recorded, and a request that names the current version makes the reads again instead of a build.

// newTodayVersioner serves today with its ETag; one lives as long as the site.
func newTodayVersioner(a *app, clk clock.Clock, dayFlag string, rd siteReaders) *candidateVersioner {
	s := newCandidateVersioner(a, clk, dayFlag, rd)
	s.static = func(query string) (string, error) { return todayStatic(a, clk, dayFlag, rd, query) }
	return s
}

// todayStatic is what the page takes from the process, the files, the request and the clock.
func todayStatic(a *app, clk clock.Clock, dayFlag string, rd siteReaders, query string) (string, error) {
	day, err := dayOrDefault(clk, dayFlag)
	if err != nil {
		return "", err
	}
	if a.profile.Zone == nil {
		return "", fmt.Errorf("%s is not set", zoneEnvName)
	}
	main, aliases, err := noticeAliases(a)
	if err != nil {
		return "", err
	}
	// the statement days of the closed legs come from this file
	var flex any
	if a.deps.loadFlexFile != nil {
		if ff, err := a.deps.loadFlexFile(filepath.Join(a.getenv("OT_HOME"), flexFileName)); err == nil {
			flex = ff
		}
	}
	now := clk.Now()
	b, err := json.Marshal([]any{buildIDOf(version), query, day, now.In(a.profile.Zone).Format(dayLayout),
		main, aliases, rd.aliasList(), householdMarginSources(a), pageStatementAliases(a), flex})
	if err != nil {
		return "", fmt.Errorf("static part: %w", err)
	}
	return string(b), nil
}

// watchSite is rd with every reader the today page reads through replaced by a recording one; a reader the page
// does not read is left out, so that none is read unrecorded.
func (l *readLog) watchSite(rd siteReaders) siteReaders {
	l.wired = true
	out := siteReaders{ledgers: rd.ledgers, structures: rd.structures, results: rd.results, review: rd.review,
		aliases: rd.aliases, ext: map[string]any{}}
	if rd.series != nil {
		out.series = loggedSeries{rd.series, l}
	}
	if rd.eod != nil {
		out.eod = loggedEod{rd.eod, l}
	}
	if rd.terms != nil {
		out.terms = loggedTerms{rd.terms, l}
	}
	if rd.catalog != nil {
		out.catalog = loggedCatalog{rd.catalog, l}
	}
	if rd.names != nil {
		out.names = loggedNames{rd.names, l}
	}
	if rd.cands != nil {
		out.cands = loggedCandidates{rd.cands, l}
	}
	if rd.marks != nil {
		out.marks = loggedMarks{rd.marks, l}
	}
	if rd.macroEvents != nil {
		out.macroEvents = loggedEvents{rd.macroEvents, l}
	}
	if rd.bars != nil {
		out.bars = loggedBars{rd.bars, l}
		if spots, ok := rd.bars.(spotRowReader); ok {
			out.bars = loggedSpotBars{loggedBars{rd.bars, l}, spots}
		}
	}
	if rd.fx != nil {
		out.fx = loggedFXRates{loggedFX{rd.fx, l}}
	}
	if rd.dividends != nil {
		out.dividends = loggedDividends{rd.dividends, l}
	}
	if rd.underlying != nil {
		out.underlying = loggedUnderlying{rd.underlying, l}
	}
	if rd.noticeAccount != nil {
		out.noticeAccount = loggedAccount{rd.noticeAccount, l}
	}
	if rd.account != nil {
		out.account = loggedAccount{rd.account, l}
	}
	if rd.optionLedger != nil {
		out.optionLedger = loggedLedger{rd.optionLedger, l}
	}
	if rd.ledger != nil {
		out.ledger = loggedLedger{rd.ledger, l}
	}
	if rd.sessions != nil {
		out.sessions = loggedSessionDays{rd.sessions, l}
	}
	if rd.earnings != nil {
		out.earnings = loggedEarnings{rd.earnings, l}
	}
	l.watchExt(rd, out.ext)
	return out
}

// watchExt puts the recording form of the readers the page families open into ext.
func (l *readLog) watchExt(rd siteReaders, ext map[string]any) {
	if f, ok := siteReaderOf[store.FactReader](rd, siteFactsKey); ok && f != nil {
		facts := loggedFacts{FactReader: f, log: l}
		facts.periods, _ = f.(companydataapi.PeriodFactReader)
		facts.filings, _ = f.(valuation_page.FilingReader)
		ext[siteFactsKey] = store.FactReader(facts)
	}
	if ids := todayStockIDs(rd); ids != nil {
		ext[siteMarketStateIDsKey] = market_state_page.StockIDReader(loggedStockIDs{ids, l})
	}
	if v, ok := siteReaderOf[vol.Reader](rd, siteVolKey); ok && v != nil {
		ext[siteVolKey] = vol.Reader(loggedVol{v, l})
	}
	if v := valuationReaderOf(rd); v != nil {
		ext[siteValuationKey] = valuation.Reader(loggedValuation{v, l})
	}
}

type loggedEod struct {
	store.OptionEodReader
	log *readLog
}

func (r loggedEod) OptionEod(ctx context.Context, id int64, from, to contracts.Day) ([]contracts.OptionEod, error) {
	return observe(ctx, r.log, fmt.Sprint("eod ", id, from, to), func(ctx context.Context) ([]contracts.OptionEod, error) {
		return r.OptionEodReader.OptionEod(ctx, id, from, to)
	})
}

type loggedTerms struct {
	store.OptionTermsReader
	log *readLog
}

func (r loggedTerms) OptionTerms(ctx context.Context, ids []int64) ([]store.OptionTerms, error) {
	ids = slices.Clone(ids)
	return observe(ctx, r.log, fmt.Sprint("terms ", ids), func(ctx context.Context) ([]store.OptionTerms, error) {
		return r.OptionTermsReader.OptionTerms(ctx, ids)
	})
}

type loggedCatalog struct {
	store.OptionEodCatalog
	log *readLog
}

func (r loggedCatalog) OptionEodLatest(ctx context.Context, since contracts.Day) ([]store.OptionEodLatest, error) {
	return observe(ctx, r.log, fmt.Sprint("catalog ", since), func(ctx context.Context) ([]store.OptionEodLatest, error) {
		return r.OptionEodCatalog.OptionEodLatest(ctx, since)
	})
}

type loggedEvents struct {
	macroevent.Reader
	log *readLog
}

func (r loggedEvents) Between(ctx context.Context, from, to contracts.Day) ([]macroevent.Event, error) {
	return observe(ctx, r.log, fmt.Sprint("events ", from, to), func(ctx context.Context) ([]macroevent.Event, error) {
		return r.Reader.Between(ctx, from, to)
	})
}

type loggedBars struct {
	bar.PriceBarReader
	log *readLog
}

func (r loggedBars) PriceBars(ctx context.Context, id int64, basis string, from, to contracts.Day) ([]contracts.PriceBar, error) {
	return observe(ctx, r.log, fmt.Sprint("bars ", id, basis, from, to), func(ctx context.Context) ([]contracts.PriceBar, error) {
		return r.PriceBarReader.PriceBars(ctx, id, basis, from, to)
	})
}

// loggedSpotBars keeps the cached spot prices of the bar store. The page shows no spot price, so none is recorded.
type loggedSpotBars struct {
	loggedBars
	spotRowReader
}

type loggedFXRates struct{ loggedFX }

func (r loggedFXRates) FxRates(ctx context.Context, pair string, from, to contracts.Day) ([]contracts.FxRate, error) {
	return observe(ctx, r.log, fmt.Sprint("fx rates ", pair, from, to), func(ctx context.Context) ([]contracts.FxRate, error) {
		return r.FxRateReader.FxRates(ctx, pair, from, to)
	})
}

type loggedDividends struct {
	dividend.Reader
	log *readLog
}

func (r loggedDividends) Dividends(ctx context.Context, id int, from, to contracts.Day) ([]contracts.DividendExpectation, error) {
	return observe(ctx, r.log, fmt.Sprint("dividends ", id, from, to), func(ctx context.Context) ([]contracts.DividendExpectation, error) {
		return r.Reader.Dividends(ctx, id, from, to)
	})
}

type loggedUnderlying struct {
	underlying.Reader
	log *readLog
}

func (r loggedUnderlying) Current(ctx context.Context) ([]underlying.Row, error) {
	return observe(ctx, r.log, "underlyings", r.Reader.Current)
}

func (r loggedAccount) Executions(ctx context.Context, alias, from, to string) ([]store.Execution, error) {
	return observe(ctx, r.log, fmt.Sprintf("executions %q %s %s", alias, from, to), func(ctx context.Context) ([]store.Execution, error) {
		return r.AccountReader.Executions(ctx, alias, from, to)
	})
}

type loggedLedger struct {
	store.OptionLedgerReader
	log *readLog
}

func (r loggedLedger) FlexTradeRows(ctx context.Context, alias string) ([]store.FlexTradeRow, error) {
	return observe(ctx, r.log, fmt.Sprintf("trades %q", alias), func(ctx context.Context) ([]store.FlexTradeRow, error) {
		return r.OptionLedgerReader.FlexTradeRows(ctx, alias)
	})
}

type latestFetch struct {
	Record store.FlexFetchRecord
	Found  bool
}

func (r loggedLedger) LatestOkFetch(ctx context.Context, login, query string) (store.FlexFetchRecord, bool, error) {
	got, err := observe(ctx, r.log, fmt.Sprintf("fetch %q %q", login, query), func(ctx context.Context) (latestFetch, error) {
		rec, found, err := r.OptionLedgerReader.LatestOkFetch(ctx, login, query)
		return latestFetch{rec, found}, err
	})
	return got.Record, got.Found, err
}

func (r loggedLedger) StoredAliases(ctx context.Context) ([]string, error) {
	return observe(ctx, r.log, "ledger aliases", r.OptionLedgerReader.StoredAliases)
}

type loggedSessionDays struct {
	store.SessionDayReader
	log *readLog
}

func (r loggedSessionDays) SessionDays(ctx context.Context, id string, from, to contracts.Day) ([]contracts.SessionDay, error) {
	return observe(ctx, r.log, fmt.Sprint("session days ", id, from, to), func(ctx context.Context) ([]contracts.SessionDay, error) {
		return r.SessionDayReader.SessionDays(ctx, id, from, to)
	})
}

type loggedEarnings struct {
	store.EarningsDateReader
	log *readLog
}

func (r loggedEarnings) EarningsDates(ctx context.Context, issuer string, from, to contracts.Day) ([]contracts.EarningsDate, error) {
	return observe(ctx, r.log, fmt.Sprint("reports ", issuer, from, to), func(ctx context.Context) ([]contracts.EarningsDate, error) {
		return r.EarningsDateReader.EarningsDates(ctx, issuer, from, to)
	})
}

type loggedFacts struct {
	store.FactReader
	periods companydataapi.PeriodFactReader
	filings valuation_page.FilingReader
	log     *readLog
}

func (r loggedFacts) FactsWithPeriodFiledBy(ctx context.Context, source, subject string, cutoff contracts.Day) ([]contracts.FundamentalFact, error) {
	if r.periods == nil {
		return nil, nil
	}
	return observe(ctx, r.log, fmt.Sprint("facts ", source, subject, cutoff), func(ctx context.Context) ([]contracts.FundamentalFact, error) {
		return r.periods.FactsWithPeriodFiledBy(ctx, source, subject, cutoff)
	})
}

func (r loggedFacts) LatestQuarterFiled(ctx context.Context, source string, subjects []string,
	cutoff contracts.Day) (map[string]contracts.Day, error) {
	if r.filings == nil {
		return nil, nil
	}
	subjects = slices.Clone(subjects)
	return observe(ctx, r.log, fmt.Sprint("filed ", source, subjects, cutoff), func(ctx context.Context) (map[string]contracts.Day, error) {
		return r.filings.LatestQuarterFiled(ctx, source, subjects, cutoff)
	})
}

type loggedStockIDs struct {
	ids market_state_page.StockIDReader
	log *readLog
}

func (r loggedStockIDs) StockIDs(ctx context.Context, names []string) ([]store.InstrumentName, error) {
	names = slices.Clone(names)
	return observe(ctx, r.log, fmt.Sprintf("stock ids %q", names), func(ctx context.Context) ([]store.InstrumentName, error) {
		return r.ids.StockIDs(ctx, names)
	})
}

type loggedVol struct {
	vol.Reader
	log *readLog
}

func (r loggedVol) VolPoints(ctx context.Context, id string, from, to contracts.Day) ([]vol.Point, error) {
	return observe(ctx, r.log, fmt.Sprint("vol ", id, from, to), func(ctx context.Context) ([]vol.Point, error) {
		return r.Reader.VolPoints(ctx, id, from, to)
	})
}
