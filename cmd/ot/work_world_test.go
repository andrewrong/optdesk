package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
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
	"github.com/andrewrong/optdesk/internal/jobs/fredseries"
	"github.com/andrewrong/optdesk/internal/jobs/ivhistory"
	jobshared "github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/reconcile"
	"github.com/andrewrong/optdesk/internal/sources"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/fillprogress"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// The world of the work ledger tests: the real fred_series and iv_history jobs behind the real backfiller and
// reconciler, a source that counts what it is asked, and stores that outlive a restart. The ledger is wired by
// startWorkLedger, as the scheduler wires it.

// wlNow is a Thursday after the close of the session (fwCalendar closes at 21:00 UTC).
var wlNow = time.Date(2026, 12, 24, 22, 0, 0, 0, time.UTC)

const wlDay = contracts.Day("2026-12-24")

// wlItems is the work ledger in memory.
type wlItems struct {
	mu    sync.Mutex
	items map[workitem.Key]workitem.Item
}

func (s *wlItems) Insert(_ context.Context, items []workitem.Item) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, it := range items {
		if _, ok := s.items[it.Key]; !ok {
			s.items[it.Key] = it
			n++
		}
	}
	return n, nil
}

func (s *wlItems) Update(_ context.Context, items []workitem.Item) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, it := range items {
		if _, ok := s.items[it.Key]; !ok {
			return fmt.Errorf("%v is not stored", it.Key)
		}
		s.items[it.Key] = it
	}
	return nil
}

func (s *wlItems) Get(_ context.Context, key workitem.Key) (workitem.Item, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	it, ok := s.items[key]
	return it, ok, nil
}

func (s *wlItems) Due(_ context.Context, now time.Time, limit int) ([]workitem.Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []workitem.Item
	for _, it := range s.items {
		open := it.State == workitem.StatePending || it.State == workitem.StateRetry ||
			it.State == workitem.StateRunning && it.Deadline.Before(now)
		if open && !it.NextTryAt.After(now) {
			out = append(out, it)
		}
	}
	slices.SortFunc(out, func(a, b workitem.Item) int {
		return strings.Compare(a.SubjectKey+string(a.Day), b.SubjectKey+string(b.Day))
	})
	return out[:min(len(out), limit)], nil
}

func (s *wlItems) Close() error { return nil }

func (s *wlItems) of(dataset, subject string, day contracts.Day) workitem.Item {
	it, _, _ := s.Get(context.Background(), workitem.Key{DatasetID: dataset, SubjectKey: subject, Day: day})
	return it
}

// wlAsked counts what the sources are asked.
type wlAsked struct {
	mu    sync.Mutex
	calls []string
}

func (a *wlAsked) add(format string, args ...any) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls = append(a.calls, fmt.Sprintf(format, args...))
}

func (a *wlAsked) all() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.calls)
}

type wlFred struct {
	*swSource
	asked *wlAsked
}

func (f wlFred) Fetch(ctx context.Context, plan sources.FetchPlan) ([]contracts.SeriesPoint, error) {
	f.asked.add("fred %s %s", strings.Join(plan.SeriesIDs, ","), plan.To)
	return f.swSource.Fetch(ctx, plan)
}

// wlHistory is the gateway: a bar of every weekday of the asked window, except the days it lacks.
type wlHistory struct {
	broker.Broker
	clk   clockwork.Clock
	asked *wlAsked
	mu    sync.Mutex
	lacks map[contracts.Day]bool
	fail  error
}

func (h *wlHistory) ResolveContract(_ context.Context, c broker.Contract) (broker.Resolved, error) {
	c.ConID = 7
	return broker.Resolved{Listed: true, Contract: c}, nil
}

func (h *wlHistory) Bars(_ context.Context, q broker.BarQuery) ([]broker.Bar, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	end := contracts.Day(q.End)
	if end == "" {
		end = contracts.Day(h.clk.Now().UTC().Format(time.DateOnly))
	}
	h.asked.add("iv %s %s", q.Contract.Symbol, end)
	if h.fail != nil {
		return nil, h.fail
	}
	var out []broker.Bar
	for _, d := range fwDays(addDays(end, 1-q.DurationDays), end) {
		if !h.lacks[d] {
			out = append(out, broker.Bar{Day: string(d), Close: "0.2"})
		}
	}
	return out, nil
}

func (h *wlHistory) Close() error { return nil }

type wlWorld struct {
	clk      *clockwork.FakeClock
	items    *wlItems
	series   *swStore
	readings *ivwStore
	source   *swSource
	history  *wlHistory
	progress *fwProgress
	queue    *fwQueue
	ledger   swLedger
	asked    *wlAsked
	log      *lockedBuffer
	// cal is the calendar of the processes.
	cal clock.Calendar

	// real is the ledger the processes open instead of items; nil: items.
	real workitem.Store

	// of the running process
	host *consoleHost
	rec  runner.Reconciler
	jobs map[string]contracts.Job
}

// newWL is a world whose stores hold every contract series up to fwDue and the readings of AAPL from 09-01, except
// the days skip names. No process runs yet: start does.
func newWL(t *testing.T, skip func(subject string, day contracts.Day) bool) *wlWorld {
	t.Helper()
	if skip == nil {
		skip = func(string, contracts.Day) bool { return false }
	}
	clk := clockwork.NewFakeClockAt(wlNow)
	asked := &wlAsked{}
	w := &wlWorld{clk: clk, items: &wlItems{items: map[workitem.Key]workitem.Item{}}, series: newSWStore(),
		readings: &ivwStore{rows: map[contracts.Day]contracts.ReadingRecord{}},
		source:   &swSource{value: 1, lacks: map[contracts.Day]bool{}},
		history:  &wlHistory{clk: clk, asked: asked, lacks: map[contracts.Day]bool{}},
		progress: newFWProgress(), queue: &fwQueue{cgPoster{clk: clk}}, ledger: swLedger{newOpsMem(fwDue)},
		asked: asked, log: &lockedBuffer{}, cal: fwCalendar{}}
	cs, err := fredseries.Contracts()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cs {
		for _, k := range completeness.ExpectedKeys(c, completeness.ObservationDay(fwDue)) {
			if !skip(k.Subject, contracts.Day(k.Day)) {
				w.series.put(swPoint(k.Subject, contracts.Day(k.Day), 1))
			}
		}
	}
	for _, d := range fwDays("2026-09-01", fwDue) {
		if !skip(ivwKey, d) {
			w.readings.seed(d)
		}
	}
	w.series.more = func(dataset string, from, to completeness.ObservationDay) []completeness.Stored {
		var out []completeness.Stored
		for _, d := range w.readings.okDays() {
			if od := completeness.ObservationDay(d); dataset == ivwView && od >= from && od <= to {
				out = append(out, completeness.Stored{Key: completeness.Key{Dataset: dataset, Subject: ivwKey, Day: od},
					Status: completeness.StatusOK, Value: "0.2"})
			}
		}
		return out
	}
	return w
}

// start runs a new process over the stores of the world.
func (w *wlWorld) start(t *testing.T) {
	t.Helper()
	fred, err := fredseries.NewWithObservations(wlFred{w.source, w.asked}, nil, w.series, w.series, w.clk)
	if err != nil {
		t.Fatal(err)
	}
	entries := []jobs.WatchEntry{{Market: "US",
		Contract: broker.Contract{SecType: "STK", Symbol: "AAPL", Exchange: "SMART", Currency: "USD", ConID: fwConID}}}
	iv, err := ivhistory.New(w.history, w.readings, w.readings, entries,
		func(s string) (string, error) { return s, nil }, w.clk)
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(w.log, nil))
	cal := jobshared.UnionCalendar(w.cal)
	w.host = newConsoleHost(w.queue, &jcLog{}, w.ledger, w.clk, log, w.queue, nil)
	a := &app{log: log, getenv: func(string) string { return "" }, deps: deps{ext: map[string]any{
		extFillPass: fillPassDeps{
			openProgress: func(context.Context, string) (fillprogress.Store, error) { return w.progress, nil },
			openSource:   func(context.Context, *app, string) (observationSource, func()) { return w.series, func() {} },
		},
		extWorkLedger: workLedgerDeps{openWork: func(context.Context, string) (workitem.Store, error) {
			if w.real != nil {
				return keptOpen{w.real}, nil
			}
			return w.items, nil
		}},
	}}}
	t.Cleanup(startFillPass(t.Context(), a, w.host, cal, "dsn"))
	wrap, stop := startWorkLedger(t.Context(), a, w.host, cal, "dsn")
	t.Cleanup(stop)
	current := wrap([]contracts.Job{fred, iv})
	w.jobs = map[string]contracts.Job{}
	for _, j := range current {
		w.jobs[j.ID()] = j
	}
	rec, bf := reconcile.NewReconciler(w.ledger, nil, cal, w.clk, current, runner.WindowRule{}, nil)
	cs, err := fredseries.Contracts()
	if err != nil {
		t.Fatal(err)
	}
	reconcile.WithGapReader(bf, reconcile.ContractGaps{Contracts: cs, Store: w.series})
	forcer, ok := bf.(runner.ForceBackfiller)
	if !ok {
		t.Fatal("the backfiller cannot force")
	}
	w.host.set(current, forcer)
	w.rec = rec
}

// turn gives the console its turns.
func (w *wlWorld) turn(t *testing.T) {
	t.Helper()
	for range 60 {
		if _, err := w.host.ConsoleTurn(t.Context(), nil); err != nil {
			t.Fatal(err)
		}
	}
}

// boot is a start followed by what the scheduler does: the check of the day and the console turns.
func (w *wlWorld) boot(t *testing.T) {
	t.Helper()
	w.start(t)
	day := contracts.Day(w.clk.Now().UTC().Format(time.DateOnly))
	if err := w.rec.Reconcile(t.Context(), day); err != nil {
		t.Fatal(err)
	}
	w.turn(t)
}

// run runs one key of a job for a day, as every path ends up doing.
func (w *wlWorld) run(t *testing.T, job string, day contracts.Day, dataset, subject string) contracts.JobResult {
	t.Helper()
	j, ok := w.jobs[job]
	if !ok {
		t.Fatal(errors.New("no job " + job))
	}
	return j.Run(t.Context(), day, []contracts.ExpectedKey{{DatasetID: dataset, SubjectKey: subject}})
}

// requestLines is "job day subjects" of every request of the two jobs from the n-th on; the other datasets of the
// fill pass have no data in this world.
func (w *wlWorld) requestLines(n int) []string {
	out := []string{}
	for _, r := range w.queue.requests()[n:] {
		if r.JobID != jobFredSeries && r.JobID != jobIvHistory {
			continue
		}
		out = append(out, r.JobID+" "+r.Day+" "+strings.Join(r.Subjects, ","))
	}
	return out
}

// keptOpen is a store that outlives the processes of the world: their stop does not close it.
type keptOpen struct{ workitem.Store }

func (keptOpen) Close() error { return nil }

// wlHolidays is fwCalendar with one weekday that has no session.
type wlHolidays struct {
	fwCalendar
	holiday contracts.Day
}

func (c wlHolidays) Session(ctx context.Context, id string, day contracts.Day) (clock.Session, error) {
	s, err := c.fwCalendar.Session(ctx, id, day)
	if day == c.holiday {
		s = clock.Session{CalendarID: id, Day: day}
	}
	return s, err
}

func (c wlHolidays) NextSession(ctx context.Context, id string, day contracts.Day) (clock.Session, error) {
	s, err := c.fwCalendar.NextSession(ctx, id, day)
	if err == nil && s.Day == c.holiday {
		return c.fwCalendar.NextSession(ctx, id, s.Day)
	}
	return s, err
}
