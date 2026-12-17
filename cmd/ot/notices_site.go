package main

import (
	"context"
	"errors"
	"slices"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/pages"
	"github.com/andrewrong/optdesk/internal/pages/option_notices_page"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/bar"
	"github.com/andrewrong/optdesk/internal/store/mark"
)

// siteNoticesRoute is the address of the page option_notices_page under the site root. The link to it in the
// bar belongs to web (docs/design/option-notices.md, Decision 10).
const siteNoticesRoute = "options/notices"

// noticesName is the name of the page option_notices_page, which pageNamed selects for ot page.
const noticesName = "option_notices_page"

// noticesReaders are the three stores of the page; a nil one gives the gap no_reader.
type noticesReaders struct {
	account  store.AccountReader
	cands    store.CandidateReader
	earn     store.EarningsDateReader
	sessions store.SessionDayReader
	closes   option_notices_page.CloseReader // nil: the rule gets no closes
	marks    mark.Reader                     // nil: an estimate alias has no option mark price
	fx       bar.FxRateReader                // nil: yen amounts get no dollar value
}

// noticeAliases reads the main alias and the aliases to show as the account job reads them: the main alias
// of accounts.toml and the aliases of the book, main first. No account id leaves
// this function. A statement alias is shown only when OT_MARGIN_SOURCES sets it to estimate. The demo profile has its own two aliases.
func noticeAliases(a *app) (string, []string, error) {
	if a.profile.Name == "demo" {
		return demoNoticesMain, []string{demoNoticesMain, demoNoticesSecond}, nil
	}
	book, err := a.loadBook()
	if err != nil {
		return "", nil, err
	}
	all := bookAliasList(book)
	stmt := statementAliases(book)
	sources := marginSources(a.getenv(marginSourcesEnv), book.Main(), all)
	out := make([]string, 0, len(all))
	for _, al := range all {
		if !slices.Contains(stmt, al) || sources[al] == marginEstimate {
			out = append(out, al)
		}
	}
	return book.Main(), out, nil
}

func init() {
	registerPage(pageFamily{name: noticesName, route: siteNoticesRoute, order: 20, build: buildNotices, named: noticesPageNamed})
}

// buildNotices builds option_notices_page per request for the day of dayFlag or today, from the readers of
// the site (opened once per process); the demo profile serves a fixed result and opens nothing. A nil zone is
// an error.
func buildNotices(ctx context.Context, a *app, clk clock.Clock, dayFlag string, rd siteReaders) ([]byte, error) {
	if a.profile.Zone == nil {
		return nil, errors.New(noticesName + ": no zone")
	}
	day, err := dayOrDefault(clk, dayFlag)
	if err != nil {
		return nil, err
	}
	p, err := newNoticesPage(a, "ot-serve", noticesReadersOf(a, rd))
	if err != nil {
		return nil, err
	}
	return p.Build(ctx, nil, day, clk.Now().UTC())
}

// noticesReadersOf picks the readers of the page from the readers of the site.
func noticesReadersOf(a *app, rd siteReaders) noticesReaders {
	return noticesReaders{account: rd.noticeAccount, cands: rd.cands, earn: rd.earnings, sessions: rd.sessions,
		closes: noticeCloses(a, rd), marks: rd.marks, fx: rd.fx}
}

// newNoticesPage calls deps.optionNoticesPage with the plain arguments (scope "notices"); the demo profile
// gets the fixed demo rule.
func newNoticesPage(a *app, runID string, r noticesReaders) (pages.Page, error) {
	main, aliases, err := noticeAliases(a)
	if err != nil {
		return pages.Page{}, err
	}
	var rule compute.OptionNotices = demoNoticeRule{}
	params := compute.NoticeParams{}
	var margin noticeMargin
	if a.profile.Name != "demo" {
		rule, params = a.deps.newOptionNotices(), a.deps.noticeParams()
		margin = noticeMargin{sources: marginSources(a.getenv(marginSourcesEnv), main, aliases), closes: r.closes, marks: r.marks, fx: r.fx}
	}
	return a.deps.optionNoticesPage(a.profile.Zone, runID, buildIDOf(version), "notices", main, aliases,
		r.account, r.cands, r.earn, r.sessions, rule, params, margin), nil
}

// noticesPageNamed returns option_notices_page for ot page and a close function: the account, candidate and
// earnings stores opened once with the pages line of .env, none with a missing line (the page shows its gap
// no_reader), or the demo readers with the demo profile (no store). A nil zone is an error raised before any
// store is opened.
func noticesPageNamed(ctx context.Context, a *app) (pages.Page, func(), error) {
	if a.profile.Zone == nil {
		return pages.Page{}, nil, errors.New(noticesName + " needs the owner's zone: " + zoneEnvName + " is not set")
	}
	if a.profile.Name == "demo" {
		p, err := newNoticesPage(a, "ot-page", noticesReaders{account: demoNoticeAccount{}, cands: demoCandidates{}})
		return p, func() {}, err
	}
	if _, _, err := noticeAliases(a); err != nil {
		return pages.Page{}, nil, err
	}
	env, err := a.envFile()
	if err != nil {
		return pages.Page{}, nil, err
	}
	dsn := env[pagesDSNName]
	if dsn == "" {
		p, err := newNoticesPage(a, "ot-page", noticesReaders{})
		return p, func() {}, err
	}
	var r noticesReaders
	var closers []func() error
	closeAll := func() {
		for _, closer := range slices.Backward(closers) {
			_ = closer()
		}
	}
	fail := func(cause error) (pages.Page, func(), error) {
		closeAll()
		return pages.Page{}, nil, openStoresError(cause, dsn)
	}
	if a.deps.openAccount != nil {
		s, err := a.deps.openAccount(ctx, dsn)
		if err != nil {
			return fail(err)
		}
		closers, r.account = append(closers, s.Close), s
	}
	if a.deps.openCandidate != nil {
		s, err := a.deps.openCandidate(ctx, dsn)
		if err != nil {
			return fail(err)
		}
		closers, r.cands = append(closers, s.Close), s
	}
	if a.deps.openEarningsDates != nil {
		s, err := a.deps.openEarningsDates(ctx, dsn)
		if err != nil {
			return fail(err)
		}
		closers, r.earn = append(closers, s.Close), s
	}
	if a.deps.openSessionDay != nil {
		s, err := a.deps.openSessionDay(ctx, dsn)
		if err != nil {
			return fail(err)
		}
		closers, r.sessions = append(closers, s.Close), s
	}
	p, err := newNoticesPage(a, "ot-page", r)
	if err != nil {
		closeAll()
		return pages.Page{}, nil, err
	}
	return p, closeAll, nil
}

var _ compute.OptionNotices = demoNoticeRule{}
