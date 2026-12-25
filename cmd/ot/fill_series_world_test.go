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

	"github.com/atombender/go-jsonschema/pkg/types"
	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/fredseries"
	jobshared "github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/reconcile"
	"github.com/andrewrong/optdesk/internal/sources"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/fillprogress"
	"github.com/andrewrong/optdesk/internal/store/observationmem"
	"github.com/andrewrong/optdesk/internal/store/seriesdef"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// The world of the fill pass tests of the macro series: the real fred_series job behind the real backfiller, a source
// that has a value for every period, and the stored points. The fill pass is the one startFillPass wires.

const (
	swDataset = "obs.series_point"
	swNoValue = "obs.series_point.no_value"
)

// swStore holds the series points and is the observation view of them, as package presence reads their table. The
// embedded memory keeps the raw rows (the source_absent evidence) and the attempts.
type swStore struct {
	*observationmem.Memory
	mu     sync.Mutex
	points map[string]map[contracts.Day]contracts.SeriesPoint
	// more answers the view of the datasets that are not the series.
	more func(dataset string, from, to completeness.ObservationDay) []completeness.Stored
}

func newSWStore() *swStore {
	return &swStore{Memory: observationmem.NewMemory(nil), points: map[string]map[contracts.Day]contracts.SeriesPoint{}}
}

func swPoint(id string, day contracts.Day, value float64) contracts.SeriesPoint {
	t, _ := time.Parse(time.DateOnly, string(day))
	return contracts.SeriesPoint{SeriesID: id, ObservationDate: types.SerializableDate{Time: t}, Value: &value, Source: "fred"}
}

func (s *swStore) put(p contracts.SeriesPoint) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.points[p.SeriesID] == nil {
		s.points[p.SeriesID] = map[contracts.Day]contracts.SeriesPoint{}
	}
	s.points[p.SeriesID][contracts.Day(p.ObservationDate.Format(time.DateOnly))] = p
}

func (s *swStore) InsertSeriesPoints(_ context.Context, rows []contracts.SeriesPoint) error {
	for _, r := range rows {
		s.put(r)
	}
	return nil
}

func (s *swStore) UpsertSeriesPoints(ctx context.Context, rows []contracts.SeriesPoint, _ string) (seriesdef.WriteCount, error) {
	return seriesdef.WriteCount{}, s.InsertSeriesPoints(ctx, rows)
}

func (s *swStore) SeriesPoints(_ context.Context, id string, from, to contracts.Day) ([]contracts.SeriesPoint, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []contracts.SeriesPoint
	for _, d := range slices.Sorted(maps.Keys(s.points[id])) {
		if d >= from && d <= to {
			out = append(out, s.points[id][d])
		}
	}
	return out, nil
}

// days are the stored days of a series in [from, to].
func (s *swStore) days(id string, from, to contracts.Day) []contracts.Day {
	rows, _ := s.SeriesPoints(context.Background(), id, from, to)
	out := []contracts.Day{}
	for _, r := range rows {
		out = append(out, contracts.Day(r.ObservationDate.Format(time.DateOnly)))
	}
	return out
}

func (s *swStore) View(ctx context.Context, dataset, subject string, from, to completeness.ObservationDay) ([]completeness.Stored, error) {
	var out []completeness.Stored
	if dataset == swDataset {
		s.mu.Lock()
		for id, days := range s.points {
			for d, p := range days {
				if p.Value == nil {
					continue
				}
				if od := completeness.ObservationDay(d); od >= from && od <= to {
					out = append(out, completeness.Stored{Key: completeness.Key{Dataset: dataset, Subject: id, Day: od},
						Status: completeness.StatusOK, Value: "1"})
				}
			}
		}
		s.mu.Unlock()
	} else if dataset == swNoValue {
		// The days whose stored row says that the source has no value, as package presence serves them.
		s.mu.Lock()
		for id, days := range s.points {
			for d, p := range days {
				if od := completeness.ObservationDay(d); p.Value == nil && od >= from && od <= to {
					out = append(out, completeness.Stored{Key: completeness.Key{Dataset: dataset, Subject: id, Day: od},
						Status: completeness.StatusOK, Value: "no_value"})
				}
			}
		}
		s.mu.Unlock()
	} else if s.more != nil {
		out = s.more(dataset, from, to)
	}
	raw, err := s.Raw(ctx, dataset, subject, from, to)
	if err != nil {
		return nil, err
	}
	for _, r := range raw {
		if r.Status == completeness.StatusSourceAbsent && !slices.ContainsFunc(out,
			func(o completeness.Stored) bool { return o.Key == r.Key }) {
			out = append(out, r)
		}
	}
	return out, nil
}

// swSource is FRED: a value for every period of the asked range, except the days it lacks.
type swSource struct {
	mu    sync.Mutex
	lacks map[contracts.Day]bool
	value float64
}

func (s *swSource) Fetch(_ context.Context, plan sources.FetchPlan) ([]contracts.SeriesPoint, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cs, err := fredseries.Contracts()
	if err != nil {
		return nil, err
	}
	var out []contracts.SeriesPoint
	for _, id := range plan.SeriesIDs {
		for _, k := range swExpected(cs, id, plan.To) {
			if d := contracts.Day(k.Day); d >= plan.From && d <= plan.To && !s.lacks[d] {
				out = append(out, swPoint(id, d, s.value))
			}
		}
	}
	return out, nil
}

// swExpected are the keys the contract of the series expects up to the day; a series without a contract has none.
func swExpected(cs []completeness.Contract, id string, to contracts.Day) []completeness.Key {
	for _, c := range cs {
		if slices.ContainsFunc(c.Expected.Subjects, func(s completeness.Subject) bool { return s.ID == id }) {
			one := c
			one.Expected.Subjects = []completeness.Subject{{ID: id}}
			return completeness.ExpectedKeys(one, completeness.ObservationDay(to))
		}
	}
	return nil
}

// swLedger answers Present with a map also for a day without marks, as the database ledger does.
type swLedger struct{ *opsMem }

func (l swLedger) Present(ctx context.Context, day contracts.Day) (map[contracts.ExpectedKey]store.PresentStatus, error) {
	got, err := l.opsMem.Present(ctx, day)
	out := map[contracts.ExpectedKey]store.PresentStatus{}
	maps.Copy(out, got)
	return out, err
}

type swWorld struct {
	clk      *clockwork.FakeClock
	store    *swStore
	source   *swSource
	progress *fwProgress
	queue    *fwQueue
	ledger   swLedger
	items    *wlItems
	host     *consoleHost
}

// newSW is a world with the given jobs, built over its store; the fill pass is wired as the scheduler wires it.
func newSW(t *testing.T, build func(w *swWorld) []contracts.Job) *swWorld {
	t.Helper()
	clk := clockwork.NewFakeClockAt(fwNow)
	w := &swWorld{clk: clk, store: newSWStore(), source: &swSource{value: 1, lacks: map[contracts.Day]bool{}},
		progress: newFWProgress(), ledger: swLedger{newOpsMem(fwDue)},
		items: &wlItems{items: map[workitem.Key]workitem.Item{}}}
	w.queue = &fwQueue{cgPoster{clk: clk}}
	current := build(w)
	cal := jobshared.UnionCalendar(fwCalendar{})
	cs, err := fredseries.Contracts()
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	w.host = newConsoleHost(w.queue, &jcLog{}, w.ledger, clk, log, w.queue, nil)
	a := &app{log: log, getenv: func(string) string { return "" }, deps: deps{ext: map[string]any{
		extFillPass: fillPassDeps{
			openProgress: func(context.Context, string) (fillprogress.Store, error) { return w.progress, nil },
			openSource:   func(context.Context, *app, string) (observationSource, func()) { return w.store, func() {} },
		},
		extWorkLedger: workLedgerDeps{openWork: func(context.Context, string) (workitem.Store, error) { return w.items, nil }},
	}}}
	t.Cleanup(startFillPass(t.Context(), a, w.host, cal, "dsn"))
	wrap, stop := startWorkLedger(t.Context(), a, w.host, cal, "dsn")
	t.Cleanup(stop)
	current = wrap(current)
	_, bf := reconcile.NewReconciler(w.ledger, nil, cal, clk, current, runner.WindowRule{}, nil)
	reconcile.WithGapReader(bf, reconcile.ContractGaps{Contracts: cs, Store: w.store})
	forcer, ok := bf.(runner.ForceBackfiller)
	if !ok {
		t.Fatal("the backfiller cannot force")
	}
	w.host.set(current, forcer)
	return w
}

// fredJob is the fred_series job of the world.
func fredJob(t *testing.T) func(*swWorld) []contracts.Job {
	return func(w *swWorld) []contracts.Job {
		j, err := fredseries.NewWithObservations(w.source, nil, w.store, w.store, w.clk)
		if err != nil {
			t.Fatal(err)
		}
		return []contracts.Job{j}
	}
}

// seedSeries stores every expected point of every contract series up to fwDue, except those skip names.
func (w *swWorld) seedSeries(t *testing.T, skip func(id string, day contracts.Day) bool) {
	t.Helper()
	cs, err := fredseries.Contracts()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cs {
		for _, k := range completeness.ExpectedKeys(c, completeness.ObservationDay(fwDue)) {
			if !skip(k.Subject, contracts.Day(k.Day)) {
				w.store.put(swPoint(k.Subject, contracts.Day(k.Day), 1))
			}
		}
	}
}

func (w *swWorld) turn(t *testing.T) {
	t.Helper()
	for range 60 {
		if _, err := w.host.ConsoleTurn(t.Context(), nil); err != nil {
			t.Fatal(err)
		}
	}
}

// requests is "job day" of every request of the jobs with the prefix, oldest first.
func (w *swWorld) requests(prefix string) []string {
	out := []string{}
	for _, r := range w.queue.requests() {
		if strings.HasPrefix(r.JobID, prefix) {
			out = append(out, r.JobID+" "+r.Day)
		}
	}
	return out
}

// wantDone fails unless the item of the day is in state and no item of the subject is open.
func wantDone(t *testing.T, w *swWorld, dataset, subject string, day contracts.Day, state workitem.State) {
	t.Helper()
	if it := w.items.of(dataset, subject, day); it.State != state {
		t.Fatalf("item of %s on %s %+v, want %s", subject, day, it, state)
	}
	open, err := w.items.Due(t.Context(), farFuture, openLimit)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range open {
		if it.DatasetID == dataset && it.SubjectKey == subject {
			t.Fatalf("item still open: %+v", it)
		}
	}
}
