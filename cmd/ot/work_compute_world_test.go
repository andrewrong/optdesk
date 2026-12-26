package main

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"
	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/figures"
	"github.com/andrewrong/optdesk/internal/compute/gonumstats"
	"github.com/andrewrong/optdesk/internal/compute/own"
	"github.com/andrewrong/optdesk/internal/compute/rules"
	"github.com/andrewrong/optdesk/internal/compute/valuation"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/computefigures"
	"github.com/andrewrong/optdesk/internal/jobs/fundamentals"
	jobshared "github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/reconcile"
	"github.com/andrewrong/optdesk/internal/sources"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/fundkey"
	"github.com/andrewrong/optdesk/internal/store/observationmem"
	"github.com/andrewrong/optdesk/internal/store/presence"
	"github.com/andrewrong/optdesk/internal/store/readingkey"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// The world of the computed items of the work ledger: the real compute_figures job over two stocks (S1, S2) and a
// bars_refresh that stores what the test feeds it, behind the real gate, pass, reconciler and backfiller. The stores
// and the ledger outlive a restart.

const (
	cwBars  = "bars_refresh"
	cwHv30  = "market.hv30_own"
	cwJob   = "compute_figures"
	cwStart = contracts.Day("2026-01-01")
)

// cwStore is the bars and the readings; it is every store compute_figures reads.
type cwStore struct {
	*observationmem.Memory
	mu   sync.Mutex
	bars map[int64]map[contracts.Day]string
	// readings by "name|kind|subject" and day.
	readings map[string]map[contracts.Day]contracts.ReadingRecord
	// wrote are the "name|subject day" of the readings written, in order.
	wrote []string
}

var cwNames = map[int64]string{1: "S1", 2: "S2"}

func cwSerial(d contracts.Day) types.SerializableDate {
	t, _ := time.Parse(time.DateOnly, string(d))
	return types.SerializableDate{Time: t}
}

func (s *cwStore) OptionEodLatest(_ context.Context, day contracts.Day) ([]store.OptionEodLatest, error) {
	return []store.OptionEodLatest{{UnderlyingID: 1, SessionDay: day}, {UnderlyingID: 2, SessionDay: day}}, nil
}

func (s *cwStore) OptionEod(_ context.Context, id int64, from, _ contracts.Day) ([]contracts.OptionEod, error) {
	return []contracts.OptionEod{{UnderlyingID: int(id), SessionDay: cwSerial(from)}}, nil
}

func (s *cwStore) OptionTerms(context.Context, []int64) ([]store.OptionTerms, error) { return nil, nil }

func (s *cwStore) InstrumentNames(_ context.Context, ids []int64) ([]store.InstrumentName, error) {
	var out []store.InstrumentName
	for _, id := range ids {
		out = append(out, store.InstrumentName{InstrumentID: id, Name: cwNames[id]})
	}
	return out, nil
}

func (s *cwStore) SessionDays(_ context.Context, calendar string, from, to contracts.Day) ([]contracts.SessionDay, error) {
	var out []contracts.SessionDay
	for _, d := range fwDays(from, to) {
		out = append(out, contracts.SessionDay{CalendarID: calendar, SessionDay: cwSerial(d), IsSession: true})
	}
	return out, nil
}

func (s *cwStore) SeriesPoints(context.Context, string, contracts.Day, contracts.Day) ([]contracts.SeriesPoint, error) {
	return nil, nil
}

func (s *cwStore) PriceBars(_ context.Context, id int64, _ string, from, to contracts.Day) ([]contracts.PriceBar, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []contracts.PriceBar
	for _, d := range fwDays(from, to) {
		if c, ok := s.bars[id][d]; ok {
			out = append(out, contracts.PriceBar{SessionDay: cwSerial(d), Close: c})
		}
	}
	return out, nil
}

func (s *cwStore) View(ctx context.Context, dataset, subject string, from, to completeness.ObservationDay) ([]completeness.Stored, error) {
	if dataset != barsDataset && dataset != presence.PriceBarCloses {
		return s.Memory.View(ctx, dataset, subject, from, to)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []completeness.Stored
	for _, id := range []int64{1, 2} {
		if subject != "" && subject != cwNames[id] {
			continue
		}
		for _, d := range fwDays(contracts.Day(from), contracts.Day(to)) {
			if c, ok := s.bars[id][d]; ok {
				out = append(out, completeness.Stored{Key: completeness.Key{Dataset: dataset, Subject: cwNames[id],
					Day: completeness.ObservationDay(d)}, Status: completeness.StatusOK, Value: c})
			}
		}
	}
	return out, nil
}

func (s *cwStore) LatestReadings(_ context.Context, name, kind, subj string, from, to contracts.Day) ([]contracts.ReadingRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows := s.readings[name+"|"+kind+"|"+subj]
	var out []contracts.ReadingRecord
	for d, r := range rows {
		if d >= from && d <= to {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b contracts.ReadingRecord) int { return a.Day.Compare(b.Day.Time) })
	return out, nil
}

func (s *cwStore) InsertReadings(_ context.Context, rows []contracts.ReadingRecord) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range rows {
		k := r.Name + "|" + r.SubjectKind + "|" + r.Subject
		if s.readings[k] == nil {
			s.readings[k] = map[contracts.Day]contracts.ReadingRecord{}
		}
		d := contracts.Day(r.Day.Format(time.DateOnly))
		s.readings[k][d] = r
		s.wrote = append(s.wrote, r.Name+"|"+r.Subject+" "+string(d))
	}
	return len(rows), nil
}

func (s *cwStore) UpsertReadings(ctx context.Context, rows []contracts.ReadingRecord) (readingkey.WriteCount, error) {
	n, err := s.InsertReadings(ctx, rows)
	return readingkey.WriteCount{Written: n}, err
}

func (s *cwStore) Close() error { return nil }

func (s *cwStore) setBar(id int64, d contracts.Day, price string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if price == "" {
		delete(s.bars[id], d)
		return
	}
	s.bars[id][d] = price
}

func (s *cwStore) written() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.wrote)
}

// cwCore is the compute core of the job.
func cwCore() compute.Figures {
	stats := gonumstats.New()
	return figures.New(stats, own.NewRolling(stats), own.NewSeriesOps(), rules.New())
}

// cwFigs counts the calls of the compute core.
type cwFigs struct {
	compute.Figures
	mu sync.Mutex
	n  int
}

func (c *cwFigs) note() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.n++
}

func (c *cwFigs) calls() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n
}

func (c *cwFigs) HistoricalVol(id string, s compute.Series, d contracts.Day) compute.Figure {
	c.note()
	return c.Figures.HistoricalVol(id, s, d)
}

func (c *cwFigs) Combine(id string, p []compute.Figure, d contracts.Day) compute.Figure {
	c.note()
	return c.Figures.Combine(id, p, d)
}

func (c *cwFigs) IvRank(id string, s compute.Series, d contracts.Day) compute.Figure {
	c.note()
	return c.Figures.IvRank(id, s, d)
}

func (c *cwFigs) IvPercentile(id string, s compute.Series, d contracts.Day) compute.Figure {
	c.note()
	return c.Figures.IvPercentile(id, s, d)
}

func (c *cwFigs) Ratio(id string, a, b compute.Series, d contracts.Day) compute.Figure {
	c.note()
	return c.Figures.Ratio(id, a, b, d)
}

func (c *cwFigs) PercentileInYears(id string, s compute.Series, d contracts.Day) compute.Figure {
	c.note()
	return c.Figures.PercentileInYears(id, s, d)
}

func (c *cwFigs) MovingAverageGap(id string, s compute.Series, d contracts.Day) compute.Figure {
	c.note()
	return c.Figures.MovingAverageGap(id, s, d)
}

// cwBarsJob is bars_refresh: a run stores the closes feed holds for its keys.
type cwBarsJob struct {
	store *cwStore
	feed  map[string]map[contracts.Day]string
	world *cwWorld
}

func (j cwBarsJob) ID() string { return cwBars }

func (j cwBarsJob) Plan(_ context.Context, day contracts.Day) ([]contracts.ExpectedKey, string, error) {
	if j.world != nil && day == j.world.noBarsPlan {
		return nil, "bars", nil
	}
	return []contracts.ExpectedKey{{DatasetID: barsDataset, SubjectKey: "S1"}, {DatasetID: barsDataset, SubjectKey: "S2"}},
		"bars", nil
}

func (j cwBarsJob) Run(_ context.Context, _ contracts.Day, keys []contracts.ExpectedKey) contracts.JobResult {
	res := contracts.JobResult{}
	if j.world != nil && j.world.barsFail {
		return contracts.JobResult{Err: ledgerError{kind: contracts.Retryable, text: "bars: broken"}}
	}
	for _, k := range keys {
		for id, name := range cwNames {
			if name != k.SubjectKey {
				continue
			}
			for d, c := range j.feed[name] {
				j.store.setBar(id, d, c)
				res.Returned++
				res.Usable++
			}
		}
	}
	return res
}

type cwWorld struct {
	clk    *clockwork.FakeClock
	store  *cwStore
	items  *wlItems
	figs   *cwFigs
	queue  *fwQueue
	ledger swLedger
	log    *lockedBuffer
	feed   map[string]map[contracts.Day]string
	// real is the ledger the processes open instead of items; nil: items.
	real workitem.Store

	// marks wraps the run ledger the reconciler reads; obs the stored days the work ledger reads.
	marks func(store.OpsLedger) store.OpsLedger
	obs   func(observationSource) observationSource
	gaps  reconcile.GapReader
	// barsFail answers every run of the bars job with an error; noBarsPlan is a day it plans nothing for.
	barsFail   bool
	noBarsPlan contracts.Day
	// facts adds the valuation step over S1 and the fundamentals job; nil: neither.
	facts *cwFacts

	host *consoleHost
	rec  runner.Reconciler
	jobs map[string]contracts.Job
}

// newCW is a world with a close of both stocks on every weekday from cwStart to wlDay, except those skip names.
func newCW(t *testing.T, skip func(subject string, day contracts.Day) bool) *cwWorld {
	t.Helper()
	clk := clockwork.NewFakeClockAt(wlNow)
	st := &cwStore{Memory: observationmem.NewMemory(nil), bars: map[int64]map[contracts.Day]string{},
		readings: map[string]map[contracts.Day]contracts.ReadingRecord{}}
	for id, name := range cwNames {
		st.bars[id] = map[contracts.Day]string{}
		for i, d := range fwDays(cwStart, wlDay) {
			if skip == nil || !skip(name, d) {
				st.bars[id][d] = []string{"100", "102", "101"}[i%3]
			}
		}
	}
	return &cwWorld{clk: clk, store: st, items: &wlItems{items: map[workitem.Key]workitem.Item{}},
		figs: &cwFigs{Figures: cwCore()}, queue: &fwQueue{cgPoster{clk: clk}},
		ledger: swLedger{newOpsMem(fwDue)}, log: &lockedBuffer{}, feed: map[string]map[contracts.Day]string{}}
}

// start runs a new process over the stores of the world.
func (w *cwWorld) start(t *testing.T) {
	t.Helper()
	s := w.store
	var marks store.OpsLedger = w.ledger
	if w.marks != nil {
		marks = w.marks(w.ledger)
	}
	stores := computefigures.ComputeStores{Catalog: s, OptionEod: s, Terms: s, Names: s, SessionDays: s, Series: s,
		Readings: s, PriceBars: s, Marks: marks}
	figures, extra, err := w.buildFigures(stores)
	if err != nil {
		t.Fatal(err)
	}
	figures = computefigures.WithBarKeys(figures, func(symbol string) string { return symbol })
	log := slog.New(slog.NewTextHandler(w.log, nil))
	cal := jobshared.UnionCalendar(fwCalendar{})
	w.host = newConsoleHost(w.queue, &jcLog{}, w.ledger, w.clk, log, w.queue, nil)
	a := &app{log: log, getenv: func(string) string { return "" }, deps: deps{ext: map[string]any{
		extWorkLedger: workLedgerDeps{
			openSource: func(context.Context, *app, string) (observationSource, func()) {
				if w.obs != nil {
					return w.obs(w.store), func() {}
				}
				return w.store, func() {}
			},
			openWork: func(context.Context, string) (workitem.Store, error) {
				if w.real != nil {
					return keptOpen{w.real}, nil
				}
				return w.items, nil
			},
		},
	}}}
	wrap, stop := startWorkLedger(t.Context(), a, w.host, cal, "dsn")
	t.Cleanup(stop)
	current := wrap(append([]contracts.Job{cwBarsJob{store: w.store, feed: w.feed, world: w}, figures}, extra...))
	w.jobs = map[string]contracts.Job{}
	for _, j := range current {
		w.jobs[j.ID()] = j
	}
	rec, bf := reconcile.NewReconciler(marks, nil, cal, w.clk, current, runner.WindowRule{}, nil)
	if w.gaps != nil {
		reconcile.WithGapReader(rec, w.gaps)
		reconcile.WithGapReader(bf, w.gaps)
	}
	forcer, ok := bf.(runner.ForceBackfiller)
	if !ok {
		t.Fatal("the backfiller cannot force")
	}
	w.host.set(current, forcer)
	w.rec = rec
}

// buildFigures is compute_figures, with the valuation step and the fundamentals job when the world has facts.
func (w *cwWorld) buildFigures(stores computefigures.ComputeStores) (contracts.Job, []contracts.Job, error) {
	units, ops := own.NewUnits(), own.NewSeriesOps()
	if w.facts == nil {
		j, err := computefigures.New(stores, w.figs, rules.New(), units, ops, w.clk)
		return j, nil, err
	}
	entries := w.facts.entries
	if entries == nil {
		entries = []jobs.WatchEntry{{Issuer: cwIssuer, Market: "US", Contract: broker.Contract{Symbol: "S1"}}}
	}
	figures, err := computefigures.NewWithValuation(stores, w.figs, rules.New(), units, ops,
		computefigures.ValuationDeps{Facts: w.facts, Entries: entries,
			StandardOf: valuation.StandardOf, BuildFilings: valuation.BuildFilings, Band: valuation.Band,
			Questions: valuation.Questions, Diagnosis: valuation.Diagnosis}, w.clk)
	if err != nil {
		return nil, nil, err
	}
	if w.facts.noJob {
		return figures, nil, nil
	}
	facts, err := fundamentals.New(w.facts, w.facts, entries, w.clk)
	return figures, []contracts.Job{facts}, err
}

const cwIssuer = "cik:0000000001"

// cwFacts is the SEC source and the fact store: what published holds is fetched, what is written is read.
type cwFacts struct {
	mu        sync.Mutex
	published []contracts.FundamentalFact
	stored    []contracts.FundamentalFact
	// none answers every fetch with "no value".
	none bool
	// down fails every fetch.
	down bool
	// entries is the watch list; nil: S1 with cwIssuer. noJob leaves the fundamentals job out.
	entries []jobs.WatchEntry
	noJob   bool
	// onRead runs once, after the next read of the facts has its answer.
	onRead func()
}

type cwNoFacts struct{}

func (cwNoFacts) Error() string             { return "sec: the company files no facts" }
func (cwNoFacts) Kind() contracts.ErrorKind { return contracts.NoValue }

type cwDown struct{}

func (cwDown) Error() string             { return "sec: status 503" }
func (cwDown) Kind() contracts.ErrorKind { return contracts.Retryable }

func (f *cwFacts) Fetch(context.Context, sources.FactPlan) ([]contracts.FundamentalFact, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return nil, cwDown{}
	}
	if f.none {
		return nil, cwNoFacts{}
	}
	return slices.Clone(f.published), nil
}

func (f *cwFacts) InsertFacts(_ context.Context, rows []contracts.FundamentalFact) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stored = append(f.stored, rows...)
	return nil
}

func (f *cwFacts) UpsertFacts(ctx context.Context, rows []contracts.FundamentalFact, _ string) (fundkey.WriteCount, error) {
	return fundkey.WriteCount{Written: len(rows)}, f.InsertFacts(ctx, rows)
}

func (f *cwFacts) FactsFiledBy(_ context.Context, _, _ string, day contracts.Day) ([]contracts.FundamentalFact, error) {
	f.mu.Lock()
	out := slices.DeleteFunc(slices.Clone(f.stored), func(x contracts.FundamentalFact) bool {
		return contracts.Day(x.Filed.Format(time.DateOnly)) > day
	})
	hook := f.onRead
	f.onRead = nil
	f.mu.Unlock()
	if hook != nil {
		hook()
	}
	return out, nil
}

func (w *cwWorld) turn(t *testing.T) {
	t.Helper()
	for range 40 {
		if _, err := w.host.ConsoleTurn(t.Context(), nil); err != nil {
			t.Fatal(err)
		}
	}
}

// boot is a start followed by the check of the day and the console turns.
func (w *cwWorld) boot(t *testing.T) {
	t.Helper()
	w.start(t)
	if err := w.rec.Reconcile(t.Context(), contracts.Day(w.clk.Now().UTC().Format(time.DateOnly))); err != nil {
		t.Fatal(err)
	}
	w.turn(t)
}

func cwKey(name, subject string) contracts.ExpectedKey {
	return contracts.ExpectedKey{DatasetID: readingsDataset, SubjectKey: name + "|underlying|" + subject}
}

// compute asks the job for one key of wlDay.
func (w *cwWorld) compute(t *testing.T, key contracts.ExpectedKey) {
	t.Helper()
	w.jobs[cwJob].Run(t.Context(), wlDay, []contracts.ExpectedKey{key})
}

// computeAll asks the job for every key it plans for wlDay, one by one.
func (w *cwWorld) computeAll(t *testing.T) {
	t.Helper()
	keys, _, err := w.jobs[cwJob].Plan(t.Context(), wlDay)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range keys {
		w.compute(t, k)
	}
}

func (w *cwWorld) item(key contracts.ExpectedKey) workitem.Item {
	return w.items.of(key.DatasetID, key.SubjectKey, wlDay)
}

// computeRequests are "day subjects" of the requests of compute_figures from the n-th request on.
func (w *cwWorld) computeRequests(n int) []string {
	var out []string
	for _, r := range w.queue.requests()[n:] {
		if r.JobID == cwJob {
			out = append(out, r.Day+" "+strings.Join(r.Subjects, ","))
		}
	}
	return out
}

// joined is the subjects of a request line.
func joined(subjects []string) string { return strings.Join(subjects, ",") }
