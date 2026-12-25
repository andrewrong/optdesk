package main

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"
	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/barsrefresh"
	"github.com/andrewrong/optdesk/internal/jobs/fxrefresh"
	jobshared "github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/sources"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/bar"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/fillprogress"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
	"github.com/andrewrong/optdesk/internal/store/observation"
)

// The world of the fill pass tests: a weekday calendar that closes at 21:00 UTC, a source that has a value for every
// session, the stored rows, the progress rows, the request queue and the real bars and fx jobs behind it.

const (
	fwKey   = "cik:0000000001" // the one stock with a progress row in most tests
	fwConID = 101
)

// fwDue is the last session whose close is three hours past at fwNow (a Thursday).
var fwNow = time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

const fwDue = contracts.Day("2026-12-23")

type fwCalendar struct{}

func (fwCalendar) Session(_ context.Context, id string, day contracts.Day) (clock.Session, error) {
	t, err := time.Parse(time.DateOnly, string(day))
	if err != nil {
		return clock.Session{}, err
	}
	s := clock.Session{CalendarID: id, Day: day, IsSession: t.Weekday() != time.Saturday && t.Weekday() != time.Sunday}
	if s.IsSession {
		s.OpenAt, s.CloseAt = t.Add(14*time.Hour), t.Add(21*time.Hour)
	}
	return s, nil
}

func (c fwCalendar) NextSession(ctx context.Context, id string, day contracts.Day) (clock.Session, error) {
	t, err := time.Parse(time.DateOnly, string(day))
	if err != nil {
		return clock.Session{}, err
	}
	for {
		t = t.AddDate(0, 0, 1)
		s, err := c.Session(ctx, id, contracts.Day(t.Format(time.DateOnly)))
		if err != nil || s.IsSession {
			return s, err
		}
	}
}

// fwDays are the sessions of [from, to].
func fwDays(from, to contracts.Day) []contracts.Day {
	a, _ := time.Parse(time.DateOnly, string(from))
	b, _ := time.Parse(time.DateOnly, string(to))
	var out []contracts.Day
	for d := a; !d.After(b); d = d.AddDate(0, 0, 1) {
		if d.Weekday() != time.Saturday && d.Weekday() != time.Sunday {
			out = append(out, contracts.Day(d.Format(time.DateOnly)))
		}
	}
	return out
}

// fwStore holds the stored bars by instrument id and the stored rates, and is the observation view of both.
type fwStore struct {
	observation.Store
	mu    sync.Mutex
	bars  map[int64]map[string]contracts.PriceBar // key: basis|day
	rates map[contracts.Day]contracts.FxRate
	// views are the (dataset, from, to) of every View call.
	views []string
	froms []completeness.ObservationDay
}

func newFWStore() *fwStore {
	return &fwStore{bars: map[int64]map[string]contracts.PriceBar{}, rates: map[contracts.Day]contracts.FxRate{}}
}

func (s *fwStore) put(r contracts.PriceBar) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := int64(r.InstrumentID)
	if s.bars[id] == nil {
		s.bars[id] = map[string]contracts.PriceBar{}
	}
	s.bars[id][string(r.Basis)+"|"+r.SessionDay.Format(time.DateOnly)] = r
}

func (s *fwStore) InsertPriceBars(_ context.Context, rows []contracts.PriceBar) (int, error) {
	for _, r := range rows {
		s.put(r)
	}
	return len(rows), nil
}

func (s *fwStore) UpsertPriceBars(_ context.Context, rows []contracts.PriceBar, _ string) (bar.BarWriteCount, error) {
	for _, r := range rows {
		s.put(r)
	}
	return bar.BarWriteCount{Written: len(rows)}, nil
}

func (s *fwStore) ReplacePriceBars(ctx context.Context, rows []contracts.PriceBar, by string) (bar.BarWriteCount, error) {
	return s.UpsertPriceBars(ctx, rows, by)
}

func (s *fwStore) PriceBars(_ context.Context, id int64, basis string, from, to contracts.Day) ([]contracts.PriceBar, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []contracts.PriceBar
	for _, k := range slices.Sorted(maps.Keys(s.bars[id])) {
		r := s.bars[id][k]
		if d := contracts.Day(r.SessionDay.Format(time.DateOnly)); string(r.Basis) == basis && d >= from && d <= to {
			out = append(out, r)
		}
	}
	return out, nil
}

// barDays are the days of the trades bars of id.
func (s *fwStore) barDays(id int64) []contracts.Day {
	rows, _ := s.PriceBars(context.Background(), id, "trades", "1900-01-01", "2999-01-01")
	out := make([]contracts.Day, 0, len(rows))
	for _, r := range rows {
		out = append(out, contracts.Day(r.SessionDay.Format(time.DateOnly)))
	}
	return out
}

// seed stores a trades bar of each day for id from the source.
func (s *fwStore) seed(id int64, source string, days ...contracts.Day) {
	for _, d := range days {
		t, _ := time.Parse(time.DateOnly, string(d))
		r := contracts.PriceBar{InstrumentID: int(id), Basis: "trades", Currency: "USD", Open: "10", High: "10", Low: "10",
			Close: "10", SessionDay: types.SerializableDate{Time: t}, ReceivedAt: fwNow}
		r.Source = "ibkr"
		if source == "yfinance" { // the stored history of yfinance has both bases
			r.Source, r.Basis = "yfinance", "adjusted_last"
			s.put(r)
			r.Basis = "trades"
		}
		s.put(r)
	}
}

func (s *fwStore) seedRates(days ...contracts.Day) {
	for _, d := range days {
		t, _ := time.Parse(time.DateOnly, string(d))
		s.rates[d] = contracts.FxRate{Pair: "USDJPY", Rate: "150", RateDay: types.SerializableDate{Time: t}}
	}
}

func (s *fwStore) InsertFxRates(_ context.Context, rows []contracts.FxRate) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range rows {
		s.rates[contracts.Day(r.RateDay.Format(time.DateOnly))] = r
	}
	return len(rows), nil
}

func (s *fwStore) UpsertFxRates(ctx context.Context, rows []contracts.FxRate, _ string) (bar.FxWriteCount, error) {
	rows = slices.DeleteFunc(slices.Clone(rows), func(r contracts.FxRate) bool { return r.Pair != "USDJPY" })
	_, err := s.InsertFxRates(ctx, rows)
	return bar.FxWriteCount{Written: len(rows)}, err
}

func (s *fwStore) FxRates(context.Context, string, contracts.Day, contracts.Day) ([]contracts.FxRate, error) {
	return nil, nil
}

func (s *fwStore) LatestFxRate(_ context.Context, pair string, asOf contracts.Day) (contracts.FxRate, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var best contracts.Day
	for d := range s.rates {
		if d <= asOf && d > best {
			best = d
		}
	}
	return s.rates[best], best != "" && pair == "USDJPY", nil
}

// View answers like the presence view: a row per key that has a value. The stock of fwConID+n is cik:...n+1.
func (s *fwStore) View(_ context.Context, dataset, _ string, from, to completeness.ObservationDay) ([]completeness.Stored, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.views = append(s.views, dataset+" "+string(from)+" "+string(to))
	s.froms = append(s.froms, from)
	var out []completeness.Stored
	add := func(subject string, d completeness.ObservationDay) {
		if d >= from && d <= to {
			out = append(out, completeness.Stored{Key: completeness.Key{Dataset: dataset, Subject: subject, Day: d},
				Status: completeness.StatusOK, Value: "1"})
		}
	}
	if dataset == fxDataset {
		for d := range s.rates {
			add("USDJPY", completeness.ObservationDay(d))
		}
		return out, nil
	}
	for id, rows := range s.bars {
		for _, r := range rows {
			if r.Basis == "trades" {
				add(fwSubject(id), completeness.ObservationDay(r.SessionDay.Format(time.DateOnly)))
			}
		}
	}
	return out, nil
}

func fwSubject(id int64) string { return "cik:" + leftPad(strconv.FormatInt(id-fwConID+1, 10)) }

func leftPad(s string) string {
	for len(s) < 10 {
		s = "0" + s
	}
	return s
}

// fwProgress is the progress store in memory.
type fwProgress struct {
	mu    sync.Mutex
	rows  map[string]fillprogress.Progress
	lists int
}

func newFWProgress() *fwProgress { return &fwProgress{rows: map[string]fillprogress.Progress{}} }

func (p *fwProgress) List(_ context.Context, ds string) ([]fillprogress.Progress, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.lists++
	out := []fillprogress.Progress{}
	for _, k := range slices.Sorted(maps.Keys(p.rows)) {
		if p.rows[k].DatasetID == ds {
			out = append(out, p.rows[k])
		}
	}
	return out, nil
}

func (p *fwProgress) Put(_ context.Context, rows []fillprogress.Progress) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, r := range rows {
		p.rows[r.DatasetID+"|"+r.SubjectKey] = r
	}
	return nil
}

func (p *fwProgress) Close() error { return nil }

func (p *fwProgress) of(ds, subject string) fillprogress.Progress {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.rows[ds+"|"+subject]
}

// fwQueue is the request queue seen by the poster and by the console.
type fwQueue struct{ cgPoster }

func (q *fwQueue) Queued(context.Context, int) ([]jobrequest.Row, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	var out []jobrequest.Row
	for _, r := range q.rows {
		if r.State == jobrequest.StateQueued {
			out = append(out, r)
		}
	}
	return out, nil
}

func (q *fwQueue) update(id int64, fn func(*jobrequest.Row)) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for i := range q.rows {
		if q.rows[i].ID == id {
			fn(&q.rows[i])
		}
	}
}

func (q *fwQueue) Claim(_ context.Context, id int64, _ time.Time) (bool, error) {
	q.update(id, func(r *jobrequest.Row) { r.State = jobrequest.StateRunning })
	return true, nil
}
func (q *fwQueue) Hold(context.Context, int64, string, time.Time) error { return nil }
func (q *fwQueue) Finish(_ context.Context, id int64, s jobrequest.State, reason string, lines []jobrequest.KeyLine, _ time.Time) error {
	q.update(id, func(r *jobrequest.Row) { r.State, r.Reason, r.Lines = s, reason, lines })
	return nil
}
func (q *fwQueue) FailRunning(context.Context, string, time.Time) error { return nil }

// fwLedger says every day has a plan.
type fwLedger struct{ store.OpsLedger }

func (fwLedger) Expected(context.Context, contracts.Day) ([]contracts.ExpectedKey, string, error) {
	return []contracts.ExpectedKey{{DatasetID: barsDataset, SubjectKey: fwKey}}, "h", nil
}

func (fwLedger) Present(context.Context, contracts.Day) (map[contracts.ExpectedKey]store.PresentStatus, error) {
	return map[contracts.ExpectedKey]store.PresentStatus{}, nil
}

// fwSource is the broker, the history client and the second bar source: it has a value for every session, unless
// down.
type fwSource struct {
	broker.Broker
	mu      sync.Mutex
	clk     clockwork.Clock
	first   contracts.Day // the source has nothing before it
	empty   bool
	fail    error
	queries int
}

func (s *fwSource) ResolveContract(_ context.Context, c broker.Contract) (broker.Resolved, error) {
	c.ConID = 7
	return broker.Resolved{Listed: true, Contract: c}, nil
}

func (s *fwSource) Bars(_ context.Context, q broker.BarQuery) ([]broker.Bar, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queries++
	if s.fail != nil || s.empty {
		return nil, s.fail
	}
	end := contracts.Day(q.End)
	if end == "" {
		end = contracts.Day(s.clk.Now().Format(time.DateOnly))
	}
	t, _ := time.Parse(time.DateOnly, string(end))
	from := contracts.Day(t.AddDate(0, 0, 1-q.DurationDays).Format(time.DateOnly))
	var out []broker.Bar
	for _, d := range fwDays(max(from, s.first), end) {
		out = append(out, broker.Bar{Day: string(d), Open: "10", High: "10", Low: "10", Close: "10"})
	}
	return out, nil
}

func (s *fwSource) Close() error { return nil }

func (s *fwSource) DailyBars(_ context.Context, req sources.BarRequest) (sources.BarResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queries++
	var res sources.BarResult
	for _, p := range req.Pairs {
		for _, d := range fwDays(max(req.From, s.first), req.To) {
			res.Bars = append(res.Bars, sources.RefBar{Pair: p, Day: d, Open: "10", High: "10", Low: "10", Close: "10", AdjClose: "10"})
		}
	}
	return res, nil
}

type fwResolver struct{}

func (fwResolver) ResolveInstrument(_ context.Context, k store.Identifier, _ store.InstrumentSpec, _ []store.Identifier) (int64, error) {
	return strconv.ParseInt(k.Value, 10, 64)
}

// fwBackfill runs the job of a request for the keys that have no value on the day.
type fwBackfill struct {
	w    *fwWorld
	jobs map[string]contracts.Job
}

func (b fwBackfill) BackfillWith(ctx context.Context, day contracts.Day, _ []string, opt runner.BackfillOptions) (runner.BackfillResult, error) {
	b.w.opts = append(b.w.opts, opt)
	job := b.jobs[opt.Job]
	keys, _, err := job.Plan(ctx, day)
	if err != nil {
		return runner.BackfillResult{}, err
	}
	res := runner.BackfillResult{Day: day}
	for _, k := range keys {
		if !b.w.wanted[k.SubjectKey] || b.w.has(ctx, k, day) {
			continue
		}
		if b.w.held[k.SubjectKey] { // another run holds the job: the key is not run
			res.Keys = append(res.Keys, runner.KeyRun{Key: k, Group: runner.GroupLeaseHeld, ReasonCode: reasonJobRunning})
			continue
		}
		run := runner.KeyRun{Key: k, Group: runner.GroupRan}
		if r := job.Run(ctx, day, []contracts.ExpectedKey{k}); r.Err != nil {
			run.ErrorCode = string(r.Err.Kind())
		}
		res.Keys = append(res.Keys, run)
	}
	return res, nil
}

type fwWorld struct {
	clk      *clockwork.FakeClock
	store    *fwStore
	progress *fwProgress
	queue    *fwQueue
	source   *fwSource
	host     *consoleHost
	wanted   map[string]bool // the subjects the test is about
	held     map[string]bool // the subjects whose key is left lease_held
	sets     []fillSet
	opts     []runner.BackfillOptions // of every request the console ran
	yfinance bool
}

func (w *fwWorld) has(ctx context.Context, k contracts.ExpectedKey, day contracts.Day) bool {
	rows, _ := w.store.View(ctx, k.DatasetID, "", completeness.ObservationDay(day), completeness.ObservationDay(day))
	return slices.ContainsFunc(rows, func(r completeness.Stored) bool { return r.Key.Subject == k.SubjectKey })
}

// newFW is a world whose fill sets are the bars of the subjects (and the rate, for subject USDJPY).
func newFW(t *testing.T, yfinance bool, subjects ...string) *fwWorld {
	t.Helper()
	clk := clockwork.NewFakeClockAt(fwNow)
	w := &fwWorld{clk: clk, store: newFWStore(), progress: newFWProgress(), wanted: map[string]bool{},
		source: &fwSource{clk: clk}, yfinance: yfinance}
	w.queue = &fwQueue{cgPoster{clk: clk}}
	var bars []string
	for _, s := range subjects {
		w.wanted[s] = true
		if s == "USDJPY" {
			w.sets = append(w.sets, fillSet{dataset: fxDataset, calendar: fxCalendarID(), subjects: []string{s}})
			continue
		}
		bars = append(bars, s)
	}
	if len(bars) > 0 {
		w.sets = append(w.sets, fillSet{dataset: barsDataset, calendar: calUS, subjects: bars})
	}
	w.restart(t)
	return w
}

// restart builds a new host and fill pass over the same stores, as a new process does.
func (w *fwWorld) restart(t *testing.T) {
	t.Helper()
	var entries []jobs.WatchEntry
	for i := range 60 {
		id := int64(fwConID + i)
		entries = append(entries, jobs.WatchEntry{Issuer: fwSubject(id), Market: "US",
			Contract: broker.Contract{SecType: "STK", Symbol: "S" + strconv.Itoa(i), Exchange: "SMART", Currency: "USD", ConID: id}})
	}
	bars, err := barsrefresh.New(w.source, w.source, fwResolver{}, w.store, w.store, entries, w.clk)
	if err != nil {
		t.Fatal(err)
	}
	cal := jobshared.UnionCalendar(fwCalendar{})
	if w.yfinance {
		if bars, err = barsrefresh.WithFallback(bars, w.source, cal); err != nil {
			t.Fatal(err)
		}
	}
	fx, err := fxrefresh.New(w.source, w.source, w.store, w.store, w.clk)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]contracts.Job{bars.ID(): bars, fx.ID(): fx}
	w.host = newConsoleHost(w.queue, &jcLog{}, fwLedger{}, w.clk, slog.New(slog.DiscardHandler), w.queue, nil)
	w.host.set([]contracts.Job{bars, fx}, fwBackfill{w: w, jobs: byID})
	w.host.setFillPass(newFillPass(w.progress, w.store, cal, w.sets))
}

// turn takes n turns of the console.
func (w *fwWorld) turn(t *testing.T, n int) {
	t.Helper()
	for range n {
		if _, err := w.host.ConsoleTurn(t.Context(), nil); err != nil {
			t.Fatal(err)
		}
	}
}

// requests is "job day" of every request made, oldest first.
func (w *fwWorld) requests() []string {
	var out []string
	for _, r := range w.queue.requests() {
		out = append(out, r.JobID+" "+r.Day)
	}
	return out
}

func (w *fwWorld) setDone(ds, subject string, start, done contracts.Day) {
	_ = w.progress.Put(context.Background(), []fillprogress.Progress{{DatasetID: ds, SubjectKey: subject, StartDay: start, DoneThrough: done}})
}
