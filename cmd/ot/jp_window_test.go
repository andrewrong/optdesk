package main

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/reconcile"
	"github.com/andrewrong/optdesk/internal/store"
)

// jpSessions are the sessions of the fake calendar: 2026-11-25 is a session of both markets, 2026-11-26 is a Tokyo
// session and a New York holiday, 2026-11-27 is a New York session and a Tokyo holiday.
type jpSessions map[string]map[contracts.Day]clock.Session

func twoMarketCalendar() jpSessions {
	ses := func(cal, day, open, closeAt string) clock.Session {
		o, _ := time.Parse(time.RFC3339, open)
		c, _ := time.Parse(time.RFC3339, closeAt)
		return clock.Session{CalendarID: cal, Day: contracts.Day(day), IsSession: true, OpenAt: o, CloseAt: c}
	}
	return jpSessions{
		"XNYS": {
			"2026-11-25": ses("XNYS", "2026-11-25", "2026-11-25T14:30:00Z", "2026-11-25T21:00:00Z"),
			"2026-11-27": ses("XNYS", "2026-11-27", "2026-11-27T14:30:00Z", "2026-11-27T18:00:00Z"),
		},
		"XTKS": {
			"2026-11-25": ses("XTKS", "2026-11-25", "2026-11-25T00:00:00Z", "2026-11-25T06:30:00Z"),
			"2026-11-26": ses("XTKS", "2026-11-26", "2026-11-26T00:00:00Z", "2026-11-26T06:30:00Z"),
		},
	}
}

func (c jpSessions) Session(_ context.Context, id string, day contracts.Day) (clock.Session, error) {
	if s, ok := c[id][day]; ok {
		return s, nil
	}
	return clock.Session{CalendarID: id, Day: day}, nil
}

func (c jpSessions) NextSession(_ context.Context, id string, day contracts.Day) (clock.Session, error) {
	var next *clock.Session
	for d, s := range c[id] {
		if d > day && (next == nil || d < next.Day) {
			next = &s
		}
	}
	if next == nil {
		return clock.Session{}, kindErrorOf{contracts.NoValue}
	}
	return *next, nil
}

type kindErrorOf struct{ kind contracts.ErrorKind }

func (e kindErrorOf) Error() string             { return string(e.kind) }
func (e kindErrorOf) Kind() contracts.ErrorKind { return e.kind }

// planLedger keeps what PlanDay stores: the expected keys and the windows by dataset and day.
type planLedger struct {
	store.OpsLedger
	mu       sync.Mutex
	expected map[contracts.Day][]contracts.ExpectedKey
	windows  map[string]store.Window
}

func (l *planLedger) Expected(_ context.Context, d contracts.Day) ([]contracts.ExpectedKey, string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.expected[d], "", nil
}

func (l *planLedger) PutExpected(_ context.Context, d contracts.Day, _ string, k []contracts.ExpectedKey) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.expected[d] = k
	return nil
}

func (l *planLedger) PutWindow(_ context.Context, w store.Window) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.windows[w.DatasetID+"|"+string(w.Day)] = w
	return nil
}

// planned is an assembled job whose Plan is replaced by one fixed key; Schedule and Window, the two answers the
// reconciler reads to place the day and the window, are the assembled job's own.
type planned struct {
	contracts.Job
	key contracts.ExpectedKey
}

func (p planned) Plan(context.Context, contracts.Day) ([]contracts.ExpectedKey, string, error) {
	return []contracts.ExpectedKey{p.key}, "h", nil
}

func (p planned) Schedule() (string, string, string, time.Duration) {
	if s, ok := p.Job.(runner.Scheduled); ok {
		return s.Schedule()
	}
	return "", "", "", 0
}

func (p planned) Window() (string, time.Duration, time.Duration) {
	if w, ok := p.Job.(runner.Windowed); ok {
		return w.Window()
	}
	return "", 0, 0
}

// assembledJobs are the instances of every per-market job the test can build, as the factory of the wiring builds
// them (the market wrapper, the listed job and the job's own manifest), each with one key of its own dataset.
func assembledJobs(t *testing.T) []contracts.Job {
	t.Helper()
	base := jobFactory{d: newDeps()}.withList(oneUSRow(), oneJPRow())
	base.compute.Catalog, base.compute.OptionEod, base.compute.Terms = ikComputeCatalog{}, ikEodReader{}, ikTerms{}
	base.compute.Names, base.compute.SessionDays, base.compute.Series = ikNames{}, ikSessions{}, ikSeries{}
	base.compute.Readings, base.compute.PriceBars = ikReadings{}, ikBars{}
	base.inst, base.bars = ikInstruments{}, ikBars{}
	var built []contracts.Job
	add := func(j contracts.Job, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		built = append(built, planned{Job: j, key: contracts.ExpectedKey{DatasetID: "ds." + j.ID(), SubjectKey: "k"}})
	}
	for _, m := range marketsOf("compute_figures") {
		f := base
		f.market = m
		add(f.computeFigures())
	}
	for _, m := range marketsOf("bars_refresh") {
		add(base.barsRefresh(ikBroker{}, ikHistory{}, m))
	}
	return built
}

func jpJobsOf(jobs []contracts.Job) []contracts.Job {
	var out []contracts.Job
	for _, j := range jobs {
		if strings.HasSuffix(j.ID(), "_jp") {
			out = append(out, j)
		}
	}
	return out
}

// planOn plans day over jobs the way the scheduler does (a reconciler with the zero window rule) and returns the
// ledger it stored into.
func planOn(t *testing.T, jobs []contracts.Job, day contracts.Day) *planLedger {
	t.Helper()
	led := &planLedger{expected: map[contracts.Day][]contracts.ExpectedKey{}, windows: map[string]store.Window{}}
	clk := fakeClock{time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)}
	rec := reconcile.NewWithRule(led, twoMarketCalendar(), clk, jobs, runner.WindowRule{})
	planner, ok := rec.(runner.DayPlanner)
	if !ok {
		t.Fatalf("%T plans no day", rec)
	}
	if err := planner.PlanDay(t.Context(), day); err != nil {
		t.Fatal(err)
	}
	return led
}

// plannedKeys are the keys the jobs themselves plan for day.
func plannedKeys(t *testing.T, jobs []contracts.Job, day contracts.Day) []contracts.ExpectedKey {
	t.Helper()
	var out []contracts.ExpectedKey
	for _, j := range jobs {
		keys, _, err := j.Plan(t.Context(), day)
		if err != nil {
			t.Fatalf("plan %s: %v", j.ID(), err)
		}
		out = append(out, keys...)
	}
	return out
}

func TestAssembledJPJobsPlannedOnUSHoliday(t *testing.T) {
	// covers: A1
	t.Parallel()
	jp := jpJobsOf(assembledJobs(t))
	if len(jp) == 0 {
		t.Fatal("the wiring assembles no _jp job")
	}
	const day = contracts.Day("2026-11-26")
	want := plannedKeys(t, jp, day)
	if len(want) == 0 {
		t.Fatal("the _jp jobs plan no key")
	}
	led := planOn(t, jp, day)
	for _, k := range want {
		if !slices.Contains(led.expected[day], k) {
			t.Errorf("key %v of a _jp job is not planned on the New York holiday", k)
		}
	}
}

func TestAssembledJPJobsSkippedOnTokyoHoliday(t *testing.T) {
	// covers: A2
	t.Parallel()
	all := assembledJobs(t)
	jp := jpJobsOf(all)
	const day = contracts.Day("2026-11-27")
	jpKeys := plannedKeys(t, jp, day)
	if len(jpKeys) == 0 {
		t.Fatal("the _jp jobs plan no key")
	}
	led := planOn(t, all, day)
	for _, k := range jpKeys {
		if slices.Contains(led.expected[day], k) && !slices.Contains(plannedKeys(t, nonJP(all), day), k) {
			t.Errorf("key %v of a _jp job is planned on the Tokyo holiday", k)
		}
	}
}

func nonJP(jobs []contracts.Job) []contracts.Job {
	var out []contracts.Job
	for _, j := range jobs {
		if !strings.HasSuffix(j.ID(), "_jp") {
			out = append(out, j)
		}
	}
	return out
}

// A failure after the Tokyo close (06:30Z) must leave the key retryable: its window closes at 06:00 JST on the next
// day (21:00Z), as late as any New York close, on a day New York is open and on one it is closed.
func TestJPAfterCloseRunRetries(t *testing.T) {
	// covers: A3
	t.Parallel()
	jp := jpJobsOf(assembledJobs(t))
	for day, wantClose := range map[contracts.Day]string{"2026-11-25": "2026-11-25T21:00:00Z", "2026-11-26": "2026-11-26T21:00:00Z"} {
		want, _ := time.Parse(time.RFC3339, wantClose)
		led := planOn(t, jp, day)
		keys := plannedKeys(t, jp, day)
		for _, k := range keys {
			if w := led.windows[k.DatasetID+"|"+string(day)]; !w.CloseAt.Equal(want) {
				t.Errorf("%s %v: window close %v, want %v", day, k, w.CloseAt, want)
			}
		}
	}
}
