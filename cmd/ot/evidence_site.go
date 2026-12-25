package main

import (
	"context"
	"sync"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/optioncandapi"
	"github.com/andrewrong/optdesk/internal/compute/optionevidence"
	"github.com/andrewrong/optdesk/internal/compute/optionevidenceapi"
	"github.com/andrewrong/optdesk/internal/compute/optionfig"
	"github.com/andrewrong/optdesk/internal/compute/optionshortlistapi"
	"github.com/andrewrong/optdesk/internal/compute/optiontierapi"
	"github.com/andrewrong/optdesk/internal/compute/settingsapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages"
	"github.com/andrewrong/optdesk/internal/pages/option_candidates_page"
	"github.com/andrewrong/optdesk/internal/pages/shared"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/bar"
	"github.com/andrewrong/optdesk/internal/store/candidatecur"
	"github.com/andrewrong/optdesk/internal/store/mark"
	"github.com/andrewrong/optdesk/internal/store/openquote"
	"github.com/andrewrong/optdesk/internal/store/optionday"
	"github.com/andrewrong/optdesk/internal/store/ownerset"
	"github.com/andrewrong/optdesk/internal/store/valuation"
	"github.com/andrewrong/optdesk/internal/strategy/risk/bsm"
)

// candidateSource is the Source of the quote of a stored candidate in obs.option_day: the candidates are made
// from the end-of-day capture, so the at-the-money row must come from the same capture (the other value of the
// store is "option_open"). It is the Source argument of the ATM picker.
const candidateSource = "option_eod"

// termsChunk is the most instrument ids one OptionTerms call accepts.
const termsChunk = 500

// candidateReaders are the readers option_candidates_page gets: the candidate and name readers, the readings
// (View), the option terms (Terms) and the option day reader (Days). The last three are nil on the named path
// (ot page) and in the demo profile, where the evidence cells are gaps.
type candidateReaders struct {
	Cands store.CandidateReader
	// CandCur reads the yen rows for the Japan group; nil on the named path (ot page) and in the demo profile.
	CandCur candidatecur.Reader
	Names   store.InstrumentNameReader
	View    store.ReadingViewReader
	Terms   store.OptionTermsReader
	Days    optionday.DayReader
	// Chains keeps the joined chains across the requests of the site; nil keeps them for one page build only.
	Chains *chainCache
	// FX is the stored USDJPY rate reader: the tier judge and the dollar values beside the yen amounts read it; nil
	// on the named path (ot page) and in the demo profile.
	FX bar.FxRateReader
	// The five fields of the tier view; all nil on the named path (ot page) and in the demo profile, where
	// short_put_tiers is null.
	Tiers      optiontierapi.Tierer
	Account    store.AccountReader
	Aliases    []string
	Owner      ownerset.Reader
	RuleParams settingsapi.RuleParams
	// MarginSources, Notices, NoticeParams, Closes and Marks give the tier view the margin usage of the aliases
	// whose OT_MARGIN_SOURCES source is real or estimate; all unset on the named path and in the demo profile,
	// where every alias is judged by cash.
	MarginSources map[string]string
	Notices       compute.OptionNotices
	NoticeParams  compute.NoticeParams
	Closes        func(context.Context, []string, contracts.Day) ([]compute.NoticeClose, error)
	Marks         mark.Reader
	// Valuation is the valuation reader of the site, for the valuation line of the company strips; nil on the
	// named path (ot page), in the demo profile and on a site with no pages line.
	Valuation valuation.Reader
	// Shortlist is the short-put shortlist rule; nil on the named path (ot page), where short_put_list is omitted.
	Shortlist optionshortlistapi.Shortlister
	// OpenRows, NameOpen and JPNames give the yen group the outcome of each JP name with no row; all three are
	// unset on the named path, in the demo profile and on a site with no open-row reader.
	OpenRows openquote.OptionOpenReader
	NameOpen optioncandapi.NewNameOpenRuleFunc
	JPNames  []string
	// Company is the ?company= key of the request: the page lists every row of that company; empty for the whole page.
	Company string
	// Price is the one current price reader; nil leaves the candidates page without a cached price.
	Price *shared.PriceReader
	// Recapture reads the state of the manual re-capture requests; nil on the named path and without a request reader.
	Recapture func(context.Context) []option_candidates_page.RecaptureState
	// ScanProgress reads the open scan progress of each market; nil on the named path and without a plan or open reader.
	ScanProgress func(context.Context) []option_candidates_page.ScanProgressRead
	// Calendar is the trading calendar for the expected day of each market; nil expects the build day.
	Calendar option_candidates_page.SessionCalendar
	// log records the reads of the build for the page version (candidates_version.go); nil records nothing.
	log *readLog
	// anew makes the resolvers of a replay; set with log.
	anew func() candidateResolvers
}

// bsmValuer adapts the Black-Scholes pricer to optionevidenceapi.Valuer, so cmd/ot is the place that joins the
// two modules.
type bsmValuer struct{ p bsm.Pricer }

var _ optionevidenceapi.Valuer = bsmValuer{}

// newBSMValuer returns the adapter as the interface, so the argument of optionevidence.New has the static type
// optionevidenceapi.Valuer.
func newBSMValuer() optionevidenceapi.Valuer { return bsmValuer{p: bsm.New()} }

// Value delegates to the held pricer.
func (b bsmValuer) Value(right, spot, strike, years, rate, vol string) (string, error) {
	return b.p.Value(right, spot, strike, years, rate, vol)
}

// newOptionCandidatesPage builds the page option_candidates_page in zone from the plain arguments; the one
// place that names option_candidates_page.Config.
func newOptionCandidatesPage(zone *time.Location, runID, buildID, scope string, r candidateReaders) pages.Page {
	return option_candidates_page.NewPage(candidatesConfig(zone, runID, buildID, scope, r))
}

// candidatesConfig is the Config newOptionCandidatesPage builds.
func candidatesConfig(zone *time.Location, runID, buildID, scope string, r candidateReaders) option_candidates_page.Config {
	cfg := option_candidates_page.Config{
		RunID: runID, BuildID: buildID, Scope: scope, Zone: zone, Candidates: r.Cands, CandCur: r.CandCur, Names: r.Names,
		Figures:  optionfig.New(),
		Evidence: newEvaluator(),
		ATMFor:   newATMFor(r.Days, r.Terms, optionevidence.NewATMPicker(), r.Chains),
		Readings: r.View,
		Tiers:    r.Tiers, Account: r.Account, Aliases: r.Aliases, Owner: r.Owner, RuleParams: r.RuleParams,
		MarginSources: r.MarginSources, Notices: r.Notices, NoticeParams: r.NoticeParams, Closes: r.Closes, Marks: r.Marks,
		Valuation: r.Valuation, Buy: newBuyPriceResolver(), FX: r.FX,
		Shortlist: r.Shortlist,
		OpenRows:  r.OpenRows, NameOpen: r.NameOpen, JPNames: r.JPNames,
		CurrentPrice: currentPriceFunc(r.Price), Recapture: r.Recapture,
		ScanProgress: r.ScanProgress, Company: r.Company, Calendar: r.Calendar,
	}
	if r.log != nil {
		r.log.watch(&cfg, r.Days, r.Terms, r.Chains, r.anew)
	}
	return cfg
}

// currentPriceFunc is the Current method of the reader, nil for no reader.
func currentPriceFunc(p *shared.PriceReader) func(context.Context, string) (shared.CurrentPrice, bool, error) {
	if p == nil {
		return nil
	}
	return p.Current
}

type chainKey struct {
	underlying int
	day        contracts.Day
}

// newATMFor returns the ATMFunc that joins the chain of an underlying on a day (ChainDay) with the option terms
// (OptionTerms, at most 500 ids per call) into ChainQuote values and lets the picker choose. The joined chain is
// kept for the life of the closure, and across closures in cache while the version mark of the chain stands. The
// marks are read once per closure, before the first chain. A nil days, terms or picker gives nil.
func newATMFor(days optionday.DayReader, terms store.OptionTermsReader, picker optionevidenceapi.ATMPicker,
	cache *chainCache) option_candidates_page.ATMFunc {
	if days == nil || terms == nil || picker == nil {
		return nil
	}
	var mu sync.Mutex
	chains := map[chainKey][]optionevidenceapi.ChainQuote{}
	var marks map[int64]map[contracts.Day]string
	marksRead := false
	read := func(ctx context.Context, key chainKey) ([]optionevidenceapi.ChainQuote, error) {
		if !marksRead {
			marks, marksRead = cache.marks(ctx, days), true
		}
		load := func() ([]optionevidenceapi.ChainQuote, error) {
			return joinChain(ctx, days, terms, int64(key.underlying), key.day)
		}
		if marks != nil {
			if mark := markOf(marks, key); mark != "" {
				return cache.get(ctx, key, mark, load)
			}
		}
		return load()
	}
	return func(ctx context.Context, underlyingID int, day, expiry contracts.Day, spot string) (string, string, error) {
		mu.Lock()
		defer mu.Unlock()
		key := chainKey{underlyingID, day}
		chain, ok := chains[key]
		if !ok {
			var err error
			if chain, err = read(ctx, key); err != nil {
				return "", "", err
			}
			chains[key] = chain
		}
		iv, strike := picker.ATM(chain, expiry, spot, candidateSource)
		return iv, strike, nil
	}
}

// joinChain copies the chain rows that have current terms into ChainQuote values.
func joinChain(ctx context.Context, days optionday.DayReader, terms store.OptionTermsReader,
	underlying int64, day contracts.Day) ([]optionevidenceapi.ChainQuote, error) {
	rows, err := days.ChainDay(ctx, underlying, day)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(rows))
	for i, r := range rows {
		ids[i] = r.InstrumentID
	}
	byID := make(map[int64]store.OptionTerms, len(ids))
	for from := 0; from < len(ids); from += termsChunk {
		to := min(from+termsChunk, len(ids))
		ts, err := terms.OptionTerms(ctx, ids[from:to])
		if err != nil {
			return nil, err
		}
		for _, t := range ts {
			byID[t.InstrumentID] = t
		}
	}
	chain := make([]optionevidenceapi.ChainQuote, 0, len(rows))
	for _, r := range rows {
		t, ok := byID[r.InstrumentID]
		if !ok {
			continue
		}
		iv := ""
		if r.Iv != nil {
			iv = *r.Iv
		}
		chain = append(chain, optionevidenceapi.ChainQuote{
			Expiry: t.ExpirationDate, Right: t.Right, Strike: t.Strike, IV: iv, Source: r.Source,
		})
	}
	return chain, nil
}
