package main

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/clock/calendar"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/calendarhours"
	"github.com/andrewrong/optdesk/internal/jobs/calendarrefresh"
	"github.com/andrewrong/optdesk/internal/jobs/dividendcapture"
	"github.com/andrewrong/optdesk/internal/jobs/earningsrefresh"
	"github.com/andrewrong/optdesk/internal/jobs/fundamentals"
	"github.com/andrewrong/optdesk/internal/jobs/macroevents"
	"github.com/andrewrong/optdesk/internal/jobs/masterfilings"
	"github.com/andrewrong/optdesk/internal/jobs/underlyingresolve"
	"github.com/andrewrong/optdesk/internal/sources"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/dividend"
	"github.com/andrewrong/optdesk/internal/store/fundkey"
	"github.com/andrewrong/optdesk/internal/store/hoursnotice"
	"github.com/andrewrong/optdesk/internal/store/macroevent"
	"github.com/andrewrong/optdesk/internal/store/thirteenf"
	"github.com/andrewrong/optdesk/internal/store/underlying"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// The world of the ledger's tests of the publication and latest-only jobs: the real jobs behind the real backfiller and
// reconciler over the harness of the account jobs (work_account_world_test.go), with sources that count what they are
// asked.

const (
	pubFacts    = "obs.fundamental_fact"
	pubFilings  = "masters.filing"
	pubMacro    = "obs.macro_event"
	pubEarnings = "obs.earnings_date"
	pubDay      = contracts.Day("2026-12-24")
)

var pubIssuers = []string{"cik:0000000001", "cik:0000000002"}

// pubCalls counts the calls of a source and answers them with err, or with nothing.
type pubCalls struct {
	mu    sync.Mutex
	asked []string
	err   error
}

func (c *pubCalls) call(what string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.asked = append(c.asked, what)
	return c.err
}

func (c *pubCalls) fail(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.err = err
}

func (c *pubCalls) calls() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.asked)
}

// asks is the number of calls for day that name subject.
func (c *pubCalls) asks(day contracts.Day, subject string) int {
	n := 0
	for _, a := range c.calls() {
		if rest, ok := strings.CutPrefix(a, string(day)+" "); ok && strings.Contains(rest, subject) {
			n++
		}
	}
	return n
}

// pubFactSource answers nothing, or err; an issuer of bad fails with its error, and one of has gets one fact. As the SEC
// source it stops at the first issuer that fails and then returns no fact at all.
type pubFactSource struct {
	pubCalls
	bad map[string]error
	has map[string]bool
}

func (s *pubFactSource) Fetch(_ context.Context, p sources.FactPlan) ([]contracts.FundamentalFact, error) {
	if err := s.call(string(p.To) + " " + strings.Join(p.Subjects, " ")); err != nil {
		return nil, err
	}
	var out []contracts.FundamentalFact
	for _, subject := range p.Subjects {
		if err := s.bad[subject]; err != nil {
			return nil, err
		}
		if s.has[subject] {
			out = append(out, contracts.FundamentalFact{DocID: subject})
		}
	}
	return out, nil
}

type pubFactStore struct{ stored *[]string }

func (pubFactStore) InsertFacts(context.Context, []contracts.FundamentalFact) error { return nil }

func (s pubFactStore) UpsertFacts(_ context.Context, facts []contracts.FundamentalFact, _ string) (fundkey.WriteCount, error) {
	for _, f := range facts {
		*s.stored = append(*s.stored, f.DocID)
	}
	return fundkey.WriteCount{}, nil
}

type pubFilingSource struct {
	sources.ThirteenFSource
	pubCalls
}

func (s *pubFilingSource) ListFilings(_ context.Context, cik string) ([]sources.ThirteenFFiling, error) {
	return nil, s.call(cik)
}

type pubFilingStore struct {
	thirteenf.Writer
	thirteenf.Reader
}

func (pubFilingStore) Filings(context.Context, string, contracts.Day) ([]thirteenf.Filing, error) {
	return nil, nil
}

type pubReleases struct{ pubCalls }

func (s *pubReleases) Dates(_ context.Context, id string, _ contracts.Day) ([]contracts.Day, error) {
	return nil, s.call(id)
}

type pubMacroStore struct{ macroevent.Writer }

func (pubMacroStore) ReplaceFuture(context.Context, string, string, contracts.Day, []macroevent.Event,
) (macroevent.Outcome, error) {
	return macroevent.Outcome{}, nil
}

type pubEarningsSource struct{ pubCalls }

func (s *pubEarningsSource) Fetch(context.Context) ([]sources.EarningsListing, error) {
	return nil, s.call("fetch")
}

type pubEarningsStore struct {
	mu   sync.Mutex
	rows []contracts.EarningsDate
}

func (s *pubEarningsStore) InsertEarningsDate(context.Context, contracts.EarningsDate) error {
	return nil
}

func (s *pubEarningsStore) UpsertEarnings(_ context.Context, rows []contracts.EarningsDate, _ string,
) (fundkey.WriteCount, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rows = append(s.rows, rows...)
	return fundkey.WriteCount{}, nil
}

func (s *pubEarningsStore) ReplayEarnings(ctx context.Context, rows []contracts.EarningsDate, by string,
) (fundkey.WriteCount, error) {
	return s.UpsertEarnings(ctx, rows, by)
}

func (s *pubEarningsStore) EarningsDates(_ context.Context, issuer string, from, to contracts.Day,
) ([]contracts.EarningsDate, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []contracts.EarningsDate
	for _, r := range s.rows {
		day := contracts.Day(r.ObservedOn.Format(time.DateOnly))
		if r.Issuer == issuer && day >= from && day <= to {
			out = append(out, r)
		}
	}
	return out, nil
}

// pubSettler is the underlying store with pending names, which leave the list once settled.
type pubSettler struct {
	underlying.Settler
	mu      sync.Mutex
	pending []underlying.Row
}

func (s *pubSettler) Pending(context.Context, time.Time) ([]underlying.Row, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.pending), nil
}

func (s *pubSettler) Settle(_ context.Context, o underlying.Outcome) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending = slices.DeleteFunc(s.pending, func(r underlying.Row) bool { return r.Key == o.Key })
	return true, nil
}

// pend adds n pending names.
func (s *pubSettler) pend(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range n {
		symbol := "N" + strconv.Itoa(100+i)
		s.pending = append(s.pending, underlying.Row{Key: "US:" + symbol, Symbol: symbol, Market: "US", Currency: "USD",
			Kind: "stock"})
	}
}

// pubBroker resolves every name, or answers the error of its calls.
type pubBroker struct {
	broker.Broker
	pubCalls
}

func (b *pubBroker) ResolveContract(_ context.Context, c broker.Contract) (broker.Resolved, error) {
	if err := b.call("resolve " + c.Symbol); err != nil {
		return broker.Resolved{}, err
	}
	c.ConID = 1
	return broker.Resolved{Listed: true, Contract: c}, nil
}

// pubSessions is the source of the session days and of IBKR's hours: it answers nothing, or the error of its calls.
type pubSessions struct{ pubCalls }

func (s *pubSessions) SessionDays(_ context.Context, id string, _, _ contracts.Day) ([]contracts.SessionDay, error) {
	if err := s.call(id); err != nil {
		return nil, err
	}
	return []contracts.SessionDay{{CalendarID: id}}, nil // a source with no days at all is a failure of the job
}

func (*pubSessions) Parse(string, string) ([]clock.HoursDay, error) { return nil, nil }

type pubSessionStore struct{ store.SessionDayStore }

func (pubSessionStore) SessionDays(context.Context, string, contracts.Day, contracts.Day) ([]contracts.SessionDay, error) {
	return nil, nil
}

func (pubSessionStore) UpsertSessionDays(context.Context, []contracts.SessionDay) error { return nil }

type pubNotices struct{ hoursnotice.Store }

func (pubNotices) Replace(context.Context, string, []hoursnotice.Notice) error { return nil }

// pubWorld is the world with its sources. jobs names the jobs of its processes.
type pubWorld struct {
	*adWorld
	facts    *pubFactSource
	filings  *pubFilingSource
	releases *pubReleases
	earnings *pubEarningsSource
	dates    *pubEarningsStore
	broker   *pubReference
	payouts  *pubDividends
	settler  *pubSettler
	gateway  *pubBroker
	sessions *pubSessions
	// stored are the issuers of the facts written.
	stored []string
	// builds counts the inner jobs the listed wrappers have built.
	builds atomic.Int64
}

// listed puts the job build gives behind the wrapper production puts it behind: a listedJob of group.
func (w *pubWorld) listed(group string, build func() (contracts.Job, error)) (contracts.Job, error) {
	f := jobFactory{clk: w.clk, list: &fakeListReader{rows: []underlying.Row{activeRow("AAA")}},
		held: func(context.Context) (map[string]bool, error) { return map[string]bool{}, nil }}
	return f.listed(group, func([]jobs.WatchEntry) (contracts.Job, error) {
		w.builds.Add(1)
		return build()
	})
}

// newPub is a world at now that runs the named jobs.
func newPub(now time.Time, ids ...string) *pubWorld {
	w := &pubWorld{adWorld: newAD(now), facts: &pubFactSource{}, filings: &pubFilingSource{},
		releases: &pubReleases{}, earnings: &pubEarningsSource{}, dates: &pubEarningsStore{},
		broker: &pubReference{}, payouts: &pubDividends{},
		settler: &pubSettler{}, gateway: &pubBroker{},
		sessions: &pubSessions{}}
	w.make = func(t *testing.T) []contracts.Job { return w.publishJobs(t, ids) }
	return w
}

func (w *pubWorld) publishJobs(t *testing.T, ids []string) []contracts.Job {
	t.Helper()
	var entries []jobs.WatchEntry
	for _, issuer := range pubIssuers {
		entries = append(entries, jobs.WatchEntry{Issuer: issuer, Market: "US"})
	}
	var out []contracts.Job
	for _, id := range ids {
		var j contracts.Job
		var err error
		switch id {
		case "fundamentals":
			j, err = fundamentals.New(w.facts, pubFactStore{&w.stored}, entries, w.clk)
		case "master_filings":
			j, err = masterfilings.New(w.filings, pubFilingStore{}, []masterfilings.Manager{{Slug: "m",
				Chain: []masterfilings.Link{{CIK: "1", NameMatch: "x"}}}}, w.clk, nil)
		case "macro_events":
			j, err = macroevents.New(w.releases, pubMacroStore{}, w.clk)
		case "earnings_refresh":
			j, err = w.listed(groupFundamentals, func() (contracts.Job, error) {
				inner, err := earningsrefresh.New(map[string]sources.EarningsSource{"US": w.earnings}, w.dates, w.dates,
					entries[:1], w.clk)
				if err != nil {
					return nil, err
				}
				m, ok := marketOfInstance(id, id)
				if !ok {
					return nil, errors.New("no US market of " + id)
				}
				return earningsrefresh.WithMarket(inner, m)
			})
		case "dividend_capture":
			var two []jobs.WatchEntry
			for i, e := range entries {
				e.Contract = broker.Contract{SecType: "STK", Symbol: "S", Currency: "USD", ConID: int64(i + 1)}
				two = append(two, e)
			}
			j, err = w.listed(groupDividends, func() (contracts.Job, error) {
				inner, err := dividendcapture.New(w.broker, pubResolver{}, w.payouts, w.payouts, two, w.clk)
				if err != nil {
					return nil, err
				}
				m, ok := marketOfInstance(id, id)
				if !ok {
					return nil, errors.New("no US market of " + id)
				}
				return dividendcapture.WithMarket(inner, m)
			})
		case "earnings_refresh_jp":
			j, err = w.listed(groupFundamentals, func() (contracts.Job, error) {
				inner, err := earningsrefresh.New(map[string]sources.EarningsSource{"JP": w.earnings}, w.dates, w.dates,
					[]jobs.WatchEntry{{Issuer: pubIssuers[0], Market: "JP"}}, w.clk)
				if err != nil {
					return nil, err
				}
				m, ok := marketOfInstance("earnings_refresh", id)
				if !ok {
					return nil, errors.New("no Tokyo market of " + id)
				}
				return earningsrefresh.WithMarket(inner, m)
			})
		case "calendar_refresh":
			j, err = calendarrefresh.New(w.sessions, pubSessionStore{}, calendar.NewDiffer(), w.clk, nil)
		case "calendar_hours_us":
			j, err = calendarhours.New("XNYS", w.gateway, w.sessions, w.sessions, pubNotices{}, w.clk, nil)
		case "underlying_resolve":
			j, err = underlyingresolve.New(w.gateway, w.settler, w.clk)
		default:
			err = errors.New("no job " + id)
		}
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, j)
	}
	return out
}

func (w *pubWorld) state(dataset, subject string, day contracts.Day) workitem.State {
	return w.item(dataset, subject, day).State
}

// pubDown is a source that cannot be reached at all.
type pubDown struct{}

func (pubDown) Error() string             { return "source unreachable" }
func (pubDown) Kind() contracts.ErrorKind { return contracts.Retryable }
func (pubDown) SourceDown() bool          { return true }

// pubReference is the broker's reference client: it answers "no dividend", a timeout for the contracts of failed, or
// err for the whole call.
type pubReference struct {
	broker.ReferenceClient
	pubCalls
	failed map[int64]bool
}

func (r *pubReference) Dividends(_ context.Context, cs []broker.Contract) ([]broker.DividendProjection, error) {
	if err := r.call("dividends"); err != nil {
		return nil, err
	}
	out := make([]broker.DividendProjection, len(cs))
	for i, c := range cs {
		out[i].Status = broker.DividendNoValue
		if r.failed[c.ConID] {
			out[i].Status = broker.DividendTimeout
		}
	}
	return out, nil
}

type pubResolver struct{}

func (pubResolver) ResolveInstrument(_ context.Context, key store.Identifier, _ store.InstrumentSpec, _ []store.Identifier,
) (int64, error) {
	return strconv.ParseInt(key.Value, 10, 64)
}

type pubDividends struct{ dividend.Store }

func (*pubDividends) UpsertDividends(context.Context, []contracts.DividendExpectation, string) (fundkey.WriteCount, error) {
	return fundkey.WriteCount{}, nil
}

func (*pubDividends) ReplayDividends(context.Context, []contracts.DividendExpectation, string) (fundkey.WriteCount, error) {
	return fundkey.WriteCount{}, nil
}

func (*pubDividends) Dividends(context.Context, int, contracts.Day, contracts.Day) ([]contracts.DividendExpectation, error) {
	return nil, nil
}
