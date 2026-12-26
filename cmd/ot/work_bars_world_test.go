package main

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/barsrefresh"
	"github.com/andrewrong/optdesk/internal/jobs/fxrefresh"
	jobshared "github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/reconcile"
	"github.com/andrewrong/optdesk/internal/sources"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/observation"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// The world of the ledger's bars and rate tests: the real bars_refresh (US) and fx_refresh jobs behind the real
// backfiller, sources that note what they are asked, and stores and a ledger that outlive a restart. It holds 85
// bar subjects, stored from the contracts' start up to fwDue.

const (
	bwStart   = contracts.Day("2026-11-24")
	bwHistory = barsDataset + ".history"
	bwSubs    = 85
)

// bwCalendar is fwCalendar without a session after last (zero: no end), so that no newer day comes due.
type bwCalendar struct {
	fwCalendar
	last contracts.Day
	// usHoliday is a day the New York calendar alone has no session.
	usHoliday contracts.Day
}

func (c bwCalendar) Session(ctx context.Context, id string, day contracts.Day) (clock.Session, error) {
	s, err := c.fwCalendar.Session(ctx, id, day)
	if (c.last != "" && day > c.last) || (id == calUS && day == c.usHoliday) {
		s = clock.Session{CalendarID: id, Day: day}
	}
	return s, err
}

func (c bwCalendar) NextSession(ctx context.Context, id string, day contracts.Day) (clock.Session, error) {
	for d := addDays(day, 1); ; d = addDays(d, 1) {
		s, err := c.Session(ctx, id, d)
		if err != nil || s.IsSession || (c.last != "" && d > addDays(c.last, 30)) {
			return s, err
		}
	}
}

// bwStore is fwStore with the subject of every instrument id.
type bwStore struct {
	*fwStore
	names map[int64]string
}

func (s bwStore) View(ctx context.Context, dataset, v string, from, to completeness.ObservationDay) ([]completeness.Stored, error) {
	if dataset != barsDataset {
		return s.fwStore.View(ctx, dataset, v, from, to)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []completeness.Stored
	for _, id := range slices.Sorted(maps.Keys(s.bars)) {
		for _, r := range s.bars[id] {
			d := completeness.ObservationDay(r.SessionDay.Format(time.DateOnly))
			if r.Basis == "trades" && d >= from && d <= to {
				out = append(out, completeness.Stored{Key: completeness.Key{Dataset: dataset, Subject: s.names[id], Day: d},
					Status: completeness.StatusOK, Value: "1"})
			}
		}
	}
	return out, nil
}

// bwSource is yfinance and the broker: it notes each symbol asked and fails for the symbols in down.
type bwSource struct {
	*fwSource
	lock  sync.Mutex
	calls []string // "yf SYMBOL from to" and "ib SYMBOL"
	down  map[string]bool
	// outage is what the gateway answers every bar call of a symbol with.
	outage  map[string]error
	actions []sources.RefAction
	ids     map[string]int64
	// failFull fails the next whole-history pulls.
	failFull int
}

func (s *bwSource) ResolveContract(_ context.Context, c broker.Contract) (broker.Resolved, error) {
	c.ConID = s.ids[c.Symbol]
	return broker.Resolved{Listed: true, Contract: c}, nil
}

func (s *bwSource) Bars(ctx context.Context, q broker.BarQuery) ([]broker.Bar, error) {
	s.lock.Lock()
	s.calls = append(s.calls, "ib "+q.Contract.Symbol)
	down, outage := s.down[q.Contract.Symbol], s.outage[q.Contract.Symbol]
	s.lock.Unlock()
	if outage != nil {
		return nil, outage
	}
	if down {
		return nil, refusedErr{}
	}
	return s.fwSource.Bars(ctx, q)
}

func (s *bwSource) DailyBars(ctx context.Context, req sources.BarRequest) (sources.BarResult, error) {
	s.lock.Lock()
	symbol := req.Pairs[0].Symbol
	s.calls = append(s.calls, "yf "+symbol+" "+string(req.From)+" "+string(req.To))
	down := s.down[symbol]
	if req.From == firstBarDay && s.failFull > 0 {
		s.failFull--
		down = true
	}
	actions := slices.Clone(s.actions)
	s.lock.Unlock()
	if down {
		return sources.BarResult{}, refusedErr{}
	}
	res, err := s.fwSource.DailyBars(ctx, req)
	for _, a := range actions {
		if a.Pair.Symbol == symbol && a.Day >= req.From && a.Day <= req.To {
			res.Actions = append(res.Actions, a)
		}
	}
	return res, err
}

// firstBarDay is the From of a whole-history pull of the bars job.
const firstBarDay = contracts.Day("1900-01-01")

func (s *bwSource) asked() []string {
	s.lock.Lock()
	defer s.lock.Unlock()
	return slices.Clone(s.calls)
}

type bwWorld struct {
	clk     *clockwork.FakeClock
	store   bwStore
	items   *wlItems
	source  *bwSource
	queue   *fwQueue
	ledger  swLedger
	cal     bwCalendar
	entries []jobs.WatchEntry
	// ids are the instrument ids of the subjects.
	ids map[string]int64

	// obs wraps the stored days the work ledger reads.
	obs func(observationSource) observationSource

	host *consoleHost
	rec  runner.Reconciler
	jobs map[string]contracts.Job
}

// bwEntry is the n-th watched stock, from 1: symbol S<n>, subject fwSubject.
func bwEntry(n int) jobs.WatchEntry {
	id := int64(fwConID + n - 1)
	return jobs.WatchEntry{Issuer: fwSubject(id), Market: "US",
		Contract: broker.Contract{SecType: "STK", Symbol: "S" + leftPad(fwSubject(id)[4:])[7:], Exchange: "SMART", Currency: "USD", ConID: id}}
}

// newBW is the world with every subject and the rate stored from bwStart to fwDue, except the days skip names.
func newBW(t *testing.T, skip func(subject string, day contracts.Day) bool) *bwWorld {
	t.Helper()
	if skip == nil {
		skip = func(string, contracts.Day) bool { return false }
	}
	clk := clockwork.NewFakeClockAt(fwNow)
	w := &bwWorld{clk: clk, store: bwStore{fwStore: newFWStore(), names: map[int64]string{}},
		items: &wlItems{items: map[workitem.Key]workitem.Item{}}, queue: &fwQueue{cgPoster{clk: clk}},
		ledger: swLedger{newOpsMem(fwDue)}, ids: map[string]int64{},
		source: &bwSource{fwSource: &fwSource{clk: clk, first: "2026-09-01"}, down: map[string]bool{}, outage: map[string]error{}, ids: map[string]int64{}}}
	m, err := barsrefresh.DefaultManifest()
	if err != nil {
		t.Fatal(err)
	}
	add := func(subject, symbol string, id int64, source string) {
		w.ids[subject], w.source.ids[symbol], w.store.names[id] = id, id, subject
		for _, d := range fwDays(bwStart, fwDue) {
			if !skip(subject, d) {
				w.store.seed(id, source, d)
			}
		}
	}
	for i, ix := range m.Indexes {
		if ix.Currency == "USD" {
			add(barsrefresh.IndexKey(ix.Symbol), ix.Symbol, int64(1000+i), "ibkr")
		}
	}
	for i, st := range m.Stocks {
		add(barsrefresh.StockKey(st.Symbol), st.Symbol, int64(2000+i), "yfinance")
	}
	w.source.ids["USD"] = 3000 // the pair of the rate
	for n := 1; len(w.ids) < bwSubs; n++ {
		e := bwEntry(n)
		w.entries = append(w.entries, e)
		add(e.Issuer, e.Contract.Symbol, e.Contract.ConID, "yfinance")
	}
	for _, d := range fwDays(bwStart, fwDue) {
		if !skip("USDJPY", d) {
			w.store.seedRates(d)
		}
	}
	return w
}

// watch adds a stock that has no stored bar to the list; it returns its subject.
func (w *bwWorld) watch() string {
	e := bwEntry(len(w.entries) + 1)
	w.entries = append(w.entries, e)
	w.ids[e.Issuer], w.source.ids[e.Contract.Symbol], w.store.names[e.Contract.ConID] = e.Contract.ConID, e.Contract.ConID, e.Issuer
	return e.Issuer
}

func (w *bwWorld) symbol(subject string) string {
	for _, e := range w.entries {
		if e.Issuer == subject {
			return e.Contract.Symbol
		}
	}
	return ""
}

// start runs a new process over the stores of the world.
func (w *bwWorld) start(t *testing.T) {
	t.Helper()
	cal := jobshared.UnionCalendar(w.cal)
	bars, err := barsrefresh.New(w.source, w.source, fwResolver{}, w.store, w.store, w.entries, w.clk)
	if err != nil {
		t.Fatal(err)
	}
	if bars, err = barsrefresh.WithFallback(bars, w.source, cal); err != nil {
		t.Fatal(err)
	}
	if bars, err = barsrefresh.WithMarket(bars, marketsOf("bars_refresh")[0]); err != nil {
		t.Fatal(err)
	}
	fx, err := fxrefresh.New(w.source, w.source, w.store, w.store, w.clk)
	if err != nil {
		t.Fatal(err)
	}
	if fx, err = fxrefresh.WithCalendars(fx, cal, fxCalendars); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	w.host = newConsoleHost(w.queue, &jcLog{}, w.ledger, w.clk, log, w.queue, nil)
	a := &app{log: log, getenv: func(string) string { return "" }, deps: deps{ext: map[string]any{
		extWorkLedger: workLedgerDeps{
			openWork: func(context.Context, string) (workitem.Store, error) { return w.items, nil },
			openSource: func(context.Context, *app, string) (observationSource, func()) {
				if w.obs != nil {
					return w.obs(w.store), func() {}
				}
				return w.store, func() {}
			},
		},
	}}}
	wrap, stop := startWorkLedger(t.Context(), a, w.host, cal, "dsn")
	t.Cleanup(stop)
	current := wrap([]contracts.Job{bars, fx})
	w.jobs = map[string]contracts.Job{}
	for _, j := range current {
		w.jobs[j.ID()] = j
	}
	rec, bf := reconcile.NewReconciler(w.ledger, nil, cal, w.clk, current, runner.WindowRule{}, nil)
	cs, _, err := catchUpContractCalendars(t.Context(), log, cal, w.entries)
	if err != nil {
		t.Fatal(err)
	}
	reconcile.WithGapReader(bf, reconcile.ContractGaps{Contracts: cs, Store: w.store})
	forcer, ok := bf.(runner.ForceBackfiller)
	if !ok {
		t.Fatal("the backfiller cannot force")
	}
	w.host.set(current, forcer)
	w.rec = rec
}

// turn gives the console its turns.
func (w *bwWorld) turn(t *testing.T) {
	t.Helper()
	for range 20 {
		if _, err := w.host.ConsoleTurn(t.Context(), nil); err != nil {
			t.Fatal(err)
		}
	}
}

// later is d on the clock, then the turns of the console.
func (w *bwWorld) later(t *testing.T, d time.Duration) {
	t.Helper()
	w.clk.Advance(d)
	w.turn(t)
}

// requestLines is "job day subjects" of every request of the two jobs.
func (w *bwWorld) requestLines() []string {
	out := []string{}
	for _, r := range w.queue.requests() {
		if r.JobID == "bars_refresh" || r.JobID == "fx_refresh" {
			out = append(out, r.JobID+" "+r.Day+" "+strings.Join(r.Subjects, ","))
		}
	}
	return out
}

// keys are "dataset day state" of the items of a subject.
func (w *bwWorld) keys(subject string) []string {
	w.items.mu.Lock()
	defer w.items.mu.Unlock()
	var out []string
	for k, it := range w.items.items {
		if k.SubjectKey == subject {
			out = append(out, k.DatasetID+" "+string(k.Day)+" "+string(it.State))
		}
	}
	slices.Sort(out)
	return out
}

// run runs one key of a job for a day, as every path ends up doing.
func (w *bwWorld) run(t *testing.T, job string, day contracts.Day, dataset, subject string) contracts.JobResult {
	t.Helper()
	return w.jobs[job].Run(t.Context(), day, []contracts.ExpectedKey{{DatasetID: dataset, SubjectKey: subject}})
}

func (bwStore) RecordAttempt(context.Context, completeness.Key, time.Time, time.Time, string, *completeness.Evidence) error {
	return nil
}

func (bwStore) Attempts(context.Context, string) ([]observation.Attempt, error) { return nil, nil }
