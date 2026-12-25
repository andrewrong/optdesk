package main

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/compute/optioncand"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/pages"
	"github.com/andrewrong/optdesk/internal/pages/option_candidates_page"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/openquote"
)

// siteCandidatesRoute is the address of the page option_candidates_page under the site root. The ninth item
// of the bar that points to it belongs to web (docs/design/option-candidates-page.md, Decision 2).
const siteCandidatesRoute = "options/candidates"

// candidatesName is the name of the page option_candidates_page, which pageNamed selects for ot page.
const candidatesName = "option_candidates_page"

func init() {
	registerPage(pageFamily{name: candidatesName, route: siteCandidatesRoute, order: 10,
		build: buildCandidates, named: candidatesPageNamed})
}

// candidateStore is the candidate store as the page reads it: the reader and the close of the connections.
type candidateStore interface {
	store.CandidateReader
	Close() error
}

// openCandidateFunc opens the candidate store with a DSN (internal/store/candidate.Open).
type openCandidateFunc func(ctx context.Context, dsn string) (candidateStore, error)

// buildCandidates builds option_candidates_page per request for the day of dayFlag or today, from the
// candidate reader of the site (rd.cands, opened once per process) and its series reader (rd.series, read for
// the DGS3MO rate of the excess yield); the demo profile reads fixed demo rows
// and opens nothing. The lookback over earlier days is the builder's. A nil zone is an error.
func buildCandidates(ctx context.Context, a *app, clk clock.Clock, dayFlag string, rd siteReaders) ([]byte, error) {
	if a.profile.Zone == nil {
		return nil, errors.New("option_candidates_page: no zone")
	}
	day, err := dayOrDefault(clk, dayFlag)
	if err != nil {
		return nil, err
	}
	log, series := readLogOf(ctx), rd.series
	jobReq, plan, openRows, runs := rd.jobReq, rd.plan, rd.open, optionReasonReader(rd)
	if log != nil {
		// The page hides a failed read of these, so they are recorded here, below the functions that read them.
		if series != nil {
			series = loggedSeries{series, log}
		}
		if jobReq != nil {
			jobReq = loggedRequests{jobReq, log}
		}
		if plan != nil {
			plan = loggedPlan{plan, log}
		}
		if openRows != nil {
			openRows = loggedOpen{openRows, log}
		}
		if runs != nil {
			runs = loggedRuns{runs, log}
		}
	}
	open := readOnce(openRows) // the scan progress and the quote times share one read of a day
	readers := candidateReaders{Cands: rd.cands, CandCur: rd.candCur, Names: rd.names, View: rd.view, Terms: rd.terms, Days: rd.days,
		Chains:    rd.chains,
		FX:        rd.fx,
		Company:   queryOf(ctx).Get("company"),
		Shortlist: newShortlister(), Price: sitePrice(a, rd, clk.Now),
		Recapture:    recaptureStates(jobReq, clk.Now(), watchMarketKeys(a)),
		ScanProgress: scanProgressReader(plan, open, runs, clk.Now()), log: log}
	readers.Calendar = siteCandidateCalendar(a, rd)
	readers.anew = func() candidateResolvers { return newCandidateResolvers(a, rd, clk.Now) }
	if a.profile.Name != "demo" {
		// The tier view: the demo profile has no stored cash or rule parameters, so it builds none.
		withTierReaders(a, rd, &readers)
		readers.Valuation = valuationReaderOf(rd)
		// The outcome of each JP name with no row needs the stored open rows; without them the page has none.
		if open != nil {
			readers.OpenRows, readers.NameOpen, readers.JPNames = open, optioncand.NewNameOpen, jpWatchNames(a)
		}
	}
	builtAt := clk.Now().UTC()
	if log != nil {
		log.builtAt = builtAt
	}
	return newCandidatesPage(a, "ot-serve", readers).Build(ctx, series, day, builtAt)
}

// withTierReaders gives r what the tier rule reads: the rule, the accounts, the owner's rule parameters and the
// margin figures. The candidates page and the stock page share it, so a contract has one judgement.
func withTierReaders(a *app, rd siteReaders, r *candidateReaders) {
	r.Tiers, r.Account, r.Aliases = newTierer(), rd.account, rd.aliasList()
	r.Owner = rd.owner
	if a.deps.newRuleParams != nil {
		r.RuleParams = a.deps.newRuleParams()
	}
	withMarginSources(a, rd, r)
}

// siteCandidateCalendar is the calendar of the page, nil without the session days or a calendar.
func siteCandidateCalendar(a *app, rd siteReaders) option_candidates_page.SessionCalendar {
	if rd.sessions == nil || a.deps.newCalendar == nil {
		return nil
	}
	return newCandidateCalendar(a.deps.newCalendar(rd.sessions))
}

// onceOpen keeps what the first read of a day gave, for one page build; it is not safe for concurrent use.
type onceOpen struct {
	r    openquote.OptionOpenReader
	days map[contracts.Day]onceRead
}

type onceRead struct {
	rows []contracts.OptionOpen
	err  error
}

// readOnce is r read once a day; a nil reader stays nil.
func readOnce(r openquote.OptionOpenReader) openquote.OptionOpenReader {
	if r == nil {
		return nil
	}
	return onceOpen{r: r, days: map[contracts.Day]onceRead{}}
}

func (o onceOpen) OptionOpen(ctx context.Context, day contracts.Day) ([]contracts.OptionOpen, error) {
	got, ok := o.days[day]
	if !ok {
		got.rows, got.err = o.r.OptionOpen(ctx, day)
		o.days[day] = got
	}
	return got.rows, got.err
}

// withMarginSources gives the tier view the margin source of each alias (OT_MARGIN_SOURCES, as the notices page
// reads it), the notices rule that computes the current margin usage and the closes and marks its estimate needs.
// A book that cannot be read or a build with no notices rule leaves every alias judged by cash.
func withMarginSources(a *app, rd siteReaders, r *candidateReaders) {
	book, err := a.loadBook()
	if err != nil || a.deps.newOptionNotices == nil || a.deps.noticeParams == nil {
		return
	}
	r.MarginSources = marginSources(a.getenv(marginSourcesEnv), book.Main(), bookAliasList(book))
	r.Notices, r.NoticeParams = a.deps.newOptionNotices(), a.deps.noticeParams()
	if c := noticeCloses(a, rd); c != nil {
		r.Closes = c.Closes
	}
	r.Marks = rd.marks
}

// jpWatchNames are the symbols of the JP stock entries of the watch list with an issuer, the entries the JP
// candidate job reads, sorted. A watch list that cannot be read gives none.
func jpWatchNames(a *app) []string {
	entries, err := loadWatch(a)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.Issuer != "" && e.Market == "JP" && e.Contract.SecType == instrumentclass.SecTypeStock {
			out = append(out, e.Contract.Symbol)
		}
	}
	sort.Strings(out)
	return out
}

// newCandidatesPage calls deps.optionCandidatesPage with the plain arguments (scope "candidates").
func newCandidatesPage(a *app, runID string, r candidateReaders) pages.Page {
	return a.deps.optionCandidatesPage(a.profile.Zone, runID, buildIDOf(version), "candidates", r)
}

// candidatesPageNamed returns option_candidates_page for ot page and a close function: the candidate store
// opened once with the pages line of .env, nil with a missing line (the page shows its gap no_reader), or the
// demo rows with the demo profile (no store). A nil zone is an error raised before any store is opened.
func candidatesPageNamed(ctx context.Context, a *app) (pages.Page, func(), error) {
	if a.profile.Zone == nil {
		return pages.Page{}, nil, errors.New(candidatesName + " needs the owner's zone: " + zoneEnvName + " is not set")
	}
	if a.profile.Name == "demo" {
		return newCandidatesPage(a, "ot-page", candidateReaders{Cands: demoCandidates{}, Names: demoOption{}}), func() {}, nil
	}
	env, err := a.envFile()
	if err != nil {
		return pages.Page{}, nil, err
	}
	dsn := env[pagesDSNName]
	if dsn == "" {
		return newCandidatesPage(a, "ot-page", candidateReaders{}), func() {}, nil
	}
	s, err := a.deps.openCandidate(ctx, dsn)
	if err != nil {
		return pages.Page{}, nil, causefDSN(err, dsn, "open candidate store with %s failed", pagesDSNName)
	}
	names, err := a.deps.openInstrumentName(ctx, dsn)
	if err != nil {
		_ = s.Close()
		return pages.Page{}, nil, causefDSN(err, dsn, "open instrument name store with %s failed", pagesDSNName)
	}
	return newCandidatesPage(a, "ot-page", candidateReaders{Cands: s, Names: names}), func() { _ = names.Close(); _ = s.Close() }, nil
}

// demoCandidates is the candidate reader of the demo profile: for every day it holds two ok rows and one
// blocked row of each of the three kinds, fixed text, ranked as stored.
type demoCandidates struct{}

// Candidates returns the demo rows of kind written on day; an unknown kind or a zero day is an error.
func (demoCandidates) Candidates(_ context.Context, day contracts.Day, kind string) ([]store.Candidate, error) {
	if day == "" {
		return nil, errors.New("demo candidates: no day")
	}
	right := "call"
	switch kind {
	case "short_put":
		right = "put"
	case "covered_call", "held_call_guard":
	default:
		return nil, fmt.Errorf("demo candidates: unknown kind %q", kind)
	}
	at := time.Date(2026, 11, 6, 21, 30, 0, 0, time.UTC)
	mk := func(id int, status, strike, yield string, rank *int, gates string) store.Candidate {
		y := yield
		d, iv := "-0.25", "0.31"
		return store.Candidate{
			SessionDay: day, RunID: "demo-run", Kind: kind, InstrumentID: id, RuleVersion: "demo",
			Issuer: "DEMO", UnderlyingID: 1, Expiry: "2026-12-18", DTE: 39, Right: right, Strike: strike,
			Multiplier: 100, BidEod: "1.20", BreakEven: "93.80", AnnualizedYield: &y, Delta: &d, Iv: &iv,
			Status: status, Gates: gates, Marks: "[]", Fits: "{}", EarningsState: "listed",
			Rank: rank, ComputedAt: at,
		}
	}
	one, two := 1, 2
	return []store.Candidate{
		mk(101, "ok", "95.00", "0.123456", &one, "[]"),
		mk(102, "ok", "90.00", "0.081200", &two, "[]"),
		mk(103, "blocked", "85.00", "0.040000", nil,
			`[{"gate":"events","status":"block","reason":"earnings_before_expiry"}]`),
	}, nil
}
