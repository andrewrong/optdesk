package main

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	jobshared "github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/reconcile"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

const (
	dwDataset = "candidates.option_candidate"
	dwItems   = "derived.option_candidates"
	dwOpen    = "obs.option_open"
)

// dwJob is a derived job of two stocks that reads the open pull of each and notes what it computes.
type dwJob struct {
	mu   sync.Mutex
	runs []string
	// during is called inside each run.
	during func()
}

func (*dwJob) ID() string { return "option_candidates" }

func (*dwJob) Rules() runner.JobRules {
	return runner.JobRules{Scheduled: true, Calendar: "XNYS", Anchor: "session_open", Offset: 5 * time.Minute,
		After: []string{"option_open"}}
}

func (*dwJob) Plan(context.Context, contracts.Day) ([]contracts.ExpectedKey, string, error) {
	return []contracts.ExpectedKey{{DatasetID: dwDataset, SubjectKey: "AAPL"}, {DatasetID: dwDataset, SubjectKey: "MSFT"}},
		"h", nil
}

func (*dwJob) Inputs(k contracts.ExpectedKey) []contracts.ExpectedKey {
	return []contracts.ExpectedKey{{DatasetID: dwOpen, SubjectKey: k.SubjectKey}}
}

func (j *dwJob) Run(_ context.Context, _ contracts.Day, keys []contracts.ExpectedKey) contracts.JobResult {
	var names []string
	for _, k := range keys {
		names = append(names, k.SubjectKey)
	}
	slices.Sort(names)
	if j.during != nil {
		j.during()
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.runs = append(j.runs, strings.Join(names, ","))
	return contracts.JobResult{Returned: len(keys), Usable: len(keys)}
}

func (j *dwJob) all() string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return fmt.Sprint(j.runs)
}

// dwWorld is a process with the derived job on the ledger, over the stores of a wlWorld.
type dwWorld struct {
	*wlWorld
	job *dwJob
}

type dueQuery interface {
	RunDue(context.Context) error
	NextDue() time.Time
}

func newDW(t *testing.T) *dwWorld {
	t.Helper()
	w := &dwWorld{wlWorld: newWL(t, nil)}
	w.restart(t)
	return w
}

// restart starts a new process over the stores of the world.
func (w *dwWorld) restart(t *testing.T) {
	t.Helper()
	w.job = &dwJob{}
	log := slog.New(slog.NewTextHandler(w.log, nil))
	cal := jobshared.UnionCalendar(w.cal)
	w.host = newConsoleHost(w.queue, &jcLog{}, w.ledger, w.clk, log, w.queue, nil)
	a := &app{log: log, getenv: func(string) string { return "" }, deps: deps{ext: map[string]any{
		extWorkLedger: workLedgerDeps{
			openSource: func(context.Context, *app, string) (observationSource, func()) { return w.series, func() {} },
			openWork:   func(context.Context, string) (workitem.Store, error) { return w.items, nil },
		},
	}}}
	wrap, stop := startWorkLedger(t.Context(), a, w.host, cal, "dsn")
	t.Cleanup(stop)
	current := wrap([]contracts.Job{w.job})
	rec, bf := reconcile.NewReconciler(w.ledger, nil, cal, w.clk, current, runner.WindowRule{}, nil)
	forcer, ok := bf.(runner.ForceBackfiller)
	if !ok {
		t.Fatal("the backfiller cannot force")
	}
	w.host.set(current, forcer)
	w.rec = rec
}

// query makes the due query and runs what it asked for.
func (w *dwWorld) query(t *testing.T) {
	t.Helper()
	q, ok := any(w.host).(dueQuery)
	if !ok {
		t.Fatal("the console host has no due query")
	}
	if err := q.RunDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	w.turn(t)
}

func (w *dwWorld) put(t *testing.T, subject string, state workitem.State, next time.Time) {
	t.Helper()
	it := workitem.Item{DatasetID: dwItems, SubjectKey: subject, Day: wlDay, State: state, NextTryAt: next}
	if _, err := w.items.Insert(t.Context(), []workitem.Item{it}); err != nil {
		t.Fatal(err)
	}
}

// covers: A1
func TestDerivedItemComputedOncePerInput(t *testing.T) {
	t.Parallel()
	w := newDW(t)
	w.put(t, "AAPL", workitem.StatePending, wlNow)
	w.put(t, "MSFT", workitem.StatePending, wlNow)
	w.query(t)
	for range 3 {
		w.clk.Advance(time.Hour)
		w.query(t)
	}
	if got := w.job.all(); got != "[AAPL,MSFT]" {
		t.Fatalf("runs = %s, want each stock computed once", got)
	}
}

// covers: A2
func TestDerivedRecomputesOnlyChangedSubject(t *testing.T) {
	t.Parallel()
	w := newDW(t)
	w.put(t, "AAPL", workitem.StatePending, wlNow)
	w.put(t, "MSFT", workitem.StatePending, wlNow)
	input := workitem.Item{DatasetID: dwOpen, SubjectKey: "AAPL", Day: wlDay,
		State: workitem.StateRetry, NextTryAt: wlNow.Add(48 * time.Hour)}
	w.query(t)
	if _, err := w.items.Insert(t.Context(), []workitem.Item{input}); err != nil {
		t.Fatal(err)
	}
	input.State, input.NextTryAt = workitem.StateDone, time.Time{}
	l := w.host.workOf()
	l.mu.Lock()
	err := l.update(t.Context(), []workitem.Item{input})
	l.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	w.query(t)
	if got := w.job.all(); got != "[AAPL,MSFT AAPL]" {
		t.Fatalf("runs = %s, want AAPL alone computed again", got)
	}
}

// covers: A4
func TestStartWithSettledLedgerDoesNothing(t *testing.T) {
	t.Parallel()
	w := newDW(t)
	w.put(t, "AAPL", workitem.StateDone, time.Time{})
	w.put(t, "MSFT", workitem.StateDone, time.Time{})
	before := len(w.items.items)
	w.query(t)
	if got := w.job.all(); got != "[]" {
		t.Fatalf("runs = %s, want none", got)
	}
	if n := len(w.queue.requests()); n != 0 {
		t.Fatalf("requests = %d, want none", n)
	}
	if len(w.items.items) != before || len(w.asked.all()) != 0 {
		t.Fatalf("items %d -> %d, asked %v: a day was planned", before, len(w.items.items), w.asked.all())
	}
}

// covers: A5
func TestDueItemRunsAlone(t *testing.T) {
	t.Parallel()
	w := newDW(t)
	w.put(t, "AAPL", workitem.StateRetry, wlNow)
	w.put(t, "MSFT", workitem.StateRetry, wlNow.Add(3*time.Hour))
	w.query(t)
	if got := w.job.all(); got != "[AAPL]" {
		t.Fatalf("runs = %s, want AAPL alone", got)
	}
}

// covers: A6
func TestHourlyDueQueryCatchesMissedTrigger(t *testing.T) {
	t.Parallel()
	w := newDW(t)
	w.query(t)
	// The item becomes due and nothing tells the process.
	w.put(t, "AAPL", workitem.StatePending, wlNow.Add(10*time.Minute))
	w.clk.Advance(time.Hour)
	w.query(t)
	if got := w.job.all(); got != "[AAPL]" {
		t.Fatalf("runs = %s, want AAPL run by the query", got)
	}
}

// covers: A7
func TestManualRetryRunsOnlyNamedItem(t *testing.T) {
	t.Parallel()
	w := newDW(t)
	w.put(t, "AAPL", workitem.StateGivenUp, time.Time{})
	w.put(t, "MSFT", workitem.StateGivenUp, time.Time{})
	if _, err := w.queue.Enqueue(t.Context(), jobrequest.Request{JobID: "option_candidates", Day: string(wlDay),
		Force: true, Scope: retryScope, Subjects: []string{"AAPL"}}); err != nil {
		t.Fatal(err)
	}
	w.turn(t)
	if got := w.job.all(); got != "[AAPL]" {
		t.Fatalf("runs = %s, want the named stock alone", got)
	}
	if got := w.items.of(dwItems, "AAPL", wlDay).State; got != workitem.StateDone {
		t.Fatalf("AAPL = %s, want its item run and done", got)
	}
	if got := w.items.of(dwItems, "MSFT", wlDay).State; got != workitem.StateGivenUp {
		t.Fatalf("MSFT = %s, want it left given up", got)
	}
}

// By the ledger alone, a turn of the request queue asks for nothing by itself.
func TestQueueTurnRunsNoPassByLedger(t *testing.T) {
	t.Parallel()
	w := newDW(t)
	w.host.workOf().runByDue()
	w.put(t, "AAPL", workitem.StatePending, wlNow)
	w.turn(t)
	if n := len(w.queue.requests()); n != 0 {
		t.Fatalf("requests = %d, want none before the due query", n)
	}
}

// waitOnOpen parks the item of AAPL on its open pull, which it returns.
func (w *dwWorld) waitOnOpen(t *testing.T) workitem.Item {
	t.Helper()
	input := workitem.Item{DatasetID: dwOpen, SubjectKey: "AAPL", Day: wlDay,
		State: workitem.StateRetry, NextTryAt: wlNow.Add(48 * time.Hour)}
	if _, err := w.items.Insert(t.Context(), []workitem.Item{input}); err != nil {
		t.Fatal(err)
	}
	w.put(t, "AAPL", workitem.StatePending, wlNow)
	w.query(t)
	if got := w.job.all(); got != "[]" {
		t.Fatalf("runs = %s, want none while the pull is open", got)
	}
	return input
}

// covers: A1
func TestDerivedItemComputedOncePerInputGivenUp(t *testing.T) {
	t.Parallel()
	w := newDW(t)
	input := w.waitOnOpen(t)
	input.State, input.NextTryAt = workitem.StateGivenUp, time.Time{}
	l := w.host.workOf()
	l.mu.Lock()
	err := l.update(t.Context(), []workitem.Item{input})
	l.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	w.query(t)
	if got := w.job.all(); got != "[AAPL]" {
		t.Fatalf("runs = %s, want AAPL computed with what there is", got)
	}
}

// covers: A1
func TestDerivedItemComputedOncePerInputEndedByJudgement(t *testing.T) {
	t.Parallel()
	w := newDW(t)
	input := w.waitOnOpen(t)
	// The judgement of the items of an account job ends the pull: its value is stored.
	set := &daySet{job: "option_open", dataset: dwOpen,
		obtained: func(context.Context, contracts.Day, string) (bool, error) { return true, nil }}
	l := w.host.workOf()
	l.mu.Lock()
	_, err := l.judgeDay(t.Context(), set, input.Key, wlNow, wlNow)
	l.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	w.query(t)
	if got := w.job.all(); got != "[AAPL]" {
		t.Fatalf("runs = %s, want AAPL computed once its pull ended", got)
	}
}

// covers: A2
func TestDerivedRecomputesOnlyChangedSubjectSettledWhileRunning(t *testing.T) {
	t.Parallel()
	w := newDW(t)
	w.put(t, "AAPL", workitem.StatePending, wlNow)
	w.put(t, "MSFT", workitem.StatePending, wlNow)
	var once sync.Once
	w.job.during = func() {
		once.Do(func() {
			input := workitem.Item{DatasetID: dwOpen, SubjectKey: "AAPL", Day: wlDay, State: workitem.StateDone}
			l := w.host.workOf()
			l.mu.Lock()
			defer l.mu.Unlock()
			if _, err := w.items.Insert(t.Context(), []workitem.Item{input}); err != nil {
				t.Error(err)
			}
			if err := l.update(t.Context(), []workitem.Item{input}); err != nil {
				t.Error(err)
			}
		})
	}
	w.query(t)
	for range 3 {
		w.clk.Advance(time.Hour)
		w.query(t)
	}
	if got := w.job.all(); got != "[AAPL,MSFT AAPL]" {
		t.Fatalf("runs = %s, want AAPL computed again for the input it missed", got)
	}
}

// arrivingQueue is a request queue that says when a request was posted.
type arrivingQueue struct {
	jobrequest.Consumer
	posted chan struct{}
}

func (q arrivingQueue) Arrived(ctx context.Context) error {
	select {
	case <-q.posted:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// covers: A3
func TestIdleHostLeavesTheRequestQueueAlone(t *testing.T) {
	t.Parallel()
	w := newDW(t)
	q := arrivingQueue{Consumer: w.host.q, posted: make(chan struct{}, 1)}
	w.host.q = q
	rec := &consoleReconciler{host: w.host}
	waiter, ok := any(rec).(interface {
		WaitRequest(context.Context) error
		RequestWaiting() bool
	})
	if !ok {
		t.Fatal("the reconciler does not say when the queue is worth reading")
	}
	q.posted <- struct{}{}
	if err := waiter.WaitRequest(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := w.queue.Enqueue(t.Context(), jobrequest.Request{JobID: "option_candidates", Day: string(wlDay),
		Force: true, Scope: retryScope, Subjects: []string{"AAPL"}}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []bool{true, false} {
		runs, err := w.host.ClaimConsole(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, run := range runs {
			run(t.Context())
		}
		if got := waiter.RequestWaiting(); got != want {
			t.Fatalf("waiting = %v after %d runs, want %v: more may be queued only after a claim that found one",
				got, len(runs), want)
		}
	}
}
