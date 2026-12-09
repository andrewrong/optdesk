package main

import (
	"context"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/reconcile"
	"github.com/andrewrong/optdesk/internal/store"
)

// The day of the fault: 2026-12-03, an XNYS session from 14:30Z to 21:00Z. The backfill of option_candidates ran at
// 13:12 Beijing time (05:12Z), on the eod chain of 12-02; option_open is slotted at 09:35 ET (14:35Z) with a run
// bound of 25 minutes and ended at 23:13 Beijing time (15:13Z).
const (
	recDay  contracts.Day = "2026-12-03"
	prevDay contracts.Day = "2026-12-02"
)

func utcAt(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

// opsMem is an in-memory store.OpsLedger.
type opsMem struct {
	mu       sync.Mutex
	expected map[contracts.Day][]contracts.ExpectedKey
	hash     map[contracts.Day]string
	present  map[contracts.Day]map[contracts.ExpectedKey]store.PresentStatus
	windows  map[string]store.Window
	runs     map[contracts.Day][]store.Run
	cursor   store.Cursor
}

func newOpsMem(cursor contracts.Day) *opsMem {
	return &opsMem{
		expected: map[contracts.Day][]contracts.ExpectedKey{}, hash: map[contracts.Day]string{},
		present: map[contracts.Day]map[contracts.ExpectedKey]store.PresentStatus{}, windows: map[string]store.Window{},
		runs: map[contracts.Day][]store.Run{}, cursor: store.Cursor{Day: cursor},
	}
}

func (l *opsMem) PutExpected(_ context.Context, d contracts.Day, h string, k []contracts.ExpectedKey) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.expected[d], l.hash[d] = slices.Clone(k), h
	return nil
}

func (l *opsMem) Expected(_ context.Context, d contracts.Day) ([]contracts.ExpectedKey, string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.expected[d]), l.hash[d], nil
}

func (l *opsMem) MarkPresent(_ context.Context, d contracts.Day, k contracts.ExpectedKey, s store.PresentStatus) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.present[d] == nil {
		l.present[d] = map[contracts.ExpectedKey]store.PresentStatus{}
	}
	l.present[d][k] = s
	return nil
}

func (l *opsMem) Present(_ context.Context, d contracts.Day) (map[contracts.ExpectedKey]store.PresentStatus, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return maps.Clone(l.present[d]), nil
}

func (l *opsMem) PutWindow(_ context.Context, w store.Window) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.windows[w.DatasetID+"|"+string(w.Day)] = w
	return nil
}

// noWindow is the NoValue error of a dataset with no window.
type noWindow struct{}

func (noWindow) Error() string             { return "no window" }
func (noWindow) Kind() contracts.ErrorKind { return contracts.NoValue }

func (l *opsMem) Window(_ context.Context, id string, d contracts.Day) (store.Window, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if w, ok := l.windows[id+"|"+string(d)]; ok {
		return w, nil
	}
	return store.Window{}, noWindow{}
}

func (l *opsMem) RecordRun(_ context.Context, r store.Run) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i, o := range l.runs[r.Day] {
		if o.ID == r.ID {
			l.runs[r.Day][i] = r
			return nil
		}
	}
	l.runs[r.Day] = append(l.runs[r.Day], r)
	return nil
}

func (l *opsMem) Runs(_ context.Context, d contracts.Day) ([]store.Run, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.runs[d]), nil
}

func (l *opsMem) SetCursor(_ context.Context, c store.Cursor) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.cursor = c
	return nil
}

func (l *opsMem) Cursor(context.Context) (store.Cursor, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cursor, nil
}

func (l *opsMem) Acquire(_ context.Context, owner string, ttl time.Duration) (store.Lease, error) {
	return store.Lease{Owner: owner, ExpiresAt: time.Time{}.Add(ttl)}, nil
}
func (l *opsMem) Release(context.Context, store.Lease) error { return nil }
func (l *opsMem) Close() error                               { return nil }

// runsOf are the runs of key on day, in the order they were recorded.
func (l *opsMem) runsOf(day contracts.Day, key contracts.ExpectedKey) []store.Run {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []store.Run
	for _, r := range l.runs[day] {
		if r.Key == key {
			out = append(out, r)
		}
	}
	return out
}

// xnys is the XNYS calendar of the two days; any other calendar or day has no session.
type xnys struct{}

func (xnys) sessions() []clock.Session {
	return []clock.Session{
		{CalendarID: "XNYS", Day: prevDay, IsSession: true, OpenAt: utcAt("2026-12-02T14:30:00Z"), CloseAt: utcAt("2026-12-02T21:00:00Z")},
		{CalendarID: "XNYS", Day: recDay, IsSession: true, OpenAt: utcAt("2026-12-03T14:30:00Z"), CloseAt: utcAt("2026-12-03T21:00:00Z")},
	}
}

func (c xnys) Session(_ context.Context, id string, day contracts.Day) (clock.Session, error) {
	for _, s := range c.sessions() {
		if id == "XNYS" && s.Day == day {
			return s, nil
		}
	}
	return clock.Session{CalendarID: id, Day: day}, nil
}

func (c xnys) NextSession(_ context.Context, id string, day contracts.Day) (clock.Session, error) {
	for _, s := range c.sessions() {
		if id == "XNYS" && s.Day > day {
			return s, nil
		}
	}
	return clock.Session{}, noWindow{}
}

// pullErr is the typed error a key of the open pull ends with.
type pullErr struct{ kind contracts.ErrorKind }

func (e pullErr) Error() string             { return "option_open key failed: " + string(e.kind) }
func (e pullErr) Kind() contracts.ErrorKind { return e.kind }

// openPull stands in for the option_open pull: three keys of the day, slotted at 09:35 ET with a run bound of 25
// minutes and the window of the session. A key answers the next error of its script (none: stored); the AAPL key stores the open quotes of the
// day in the chain store when it succeeds.
type openPull struct {
	cs *chainStore

	mu     sync.Mutex
	script map[string][]contracts.ErrorKind
}

var openSubjects = []string{"US:AAPL", "US:MSFT", "US:XOM"}

func (p *openPull) ID() string { return "option_open" }

func (p *openPull) Plan(context.Context, contracts.Day) ([]contracts.ExpectedKey, string, error) {
	keys := make([]contracts.ExpectedKey, 0, len(openSubjects))
	for _, s := range openSubjects {
		keys = append(keys, contracts.ExpectedKey{DatasetID: "option.open_quote", SubjectKey: s})
	}
	return keys, "open-plan", nil
}

func (p *openPull) Run(_ context.Context, day contracts.Day, keys []contracts.ExpectedKey) contracts.JobResult {
	p.mu.Lock()
	defer p.mu.Unlock()
	subject := keys[0].SubjectKey
	if errs := p.script[subject]; len(errs) > 0 {
		p.script[subject] = errs[1:]
		return contracts.JobResult{Err: pullErr{kind: errs[0]}}
	}
	if subject == "US:AAPL" {
		p.cs.storeOpen(day)
	}
	return contracts.JobResult{Returned: 1, Usable: 1}
}

func (p *openPull) Schedule() (string, string, string, time.Duration) {
	return "XNYS", "session_open", "America/New_York", 5 * time.Minute
}
func (p *openPull) RunBound() time.Duration { return 25 * time.Minute }

// Window is the window of the real pull: its keys open and close with the XNYS session.
func (p *openPull) Window() (string, time.Duration, time.Duration) { return "XNYS", 0, 0 }

// recomputeRig is the scheduler of one day: the real reconciler over option_open and the option_candidates the
// factory wires (listed, over the chain store), with an in-memory ledger and a fake clock.
type recomputeRig struct {
	clk  *clockwork.FakeClock
	ops  *opsMem
	cs   *chainStore
	cand contracts.Job
	rec  runner.DetachedReconciler
}

var candKey = contracts.ExpectedKey{DatasetID: "candidates.option_candidate", SubjectKey: "cik:0000320193"}

// newRecomputeRig builds the rig and runs the backfill of option_candidates at 05:12Z: the wired job computes on the
// eod chain of 12-02 (option_open has stored nothing yet) and the ledger holds its done run and present mark.
func newRecomputeRig(t *testing.T, script map[string][]contracts.ErrorKind) *recomputeRig {
	t.Helper()
	clk := clockwork.NewFakeClockAt(utcAt("2026-12-03T05:12:00Z"))
	cs := newChainStore(prevDay, "2026-11-28", "2026-12-01", prevDay, recDay)
	f := candidatesFactory(cs, clk, false)
	cand, err := f.optionCandidates()
	if err != nil {
		t.Fatal(err)
	}
	keys, _, err := cand.Plan(context.Background(), recDay)
	if err != nil || !slices.Equal(keys, []contracts.ExpectedKey{candKey}) {
		t.Fatalf("plan %v %v", keys, err)
	}
	if res := cand.Run(context.Background(), recDay, keys); res.Err != nil || res.Returned == 0 {
		t.Fatalf("backfill run: %+v", res)
	}
	ops := newOpsMem(prevDay)
	_ = ops.RecordRun(context.Background(), store.Run{
		ID: "2026-12-03|candidates.option_candidate|cik:0000320193|1", Day: recDay, Key: candKey, Status: store.RunDone,
		HeartbeatAt: clk.Now(), FinishedAt: clk.Now(), ReturnedN: 1, UsableN: 1, ReasonCode: "backfill",
	})
	_ = ops.MarkPresent(context.Background(), recDay, candKey, store.StatusPresent)
	pull := &openPull{cs: cs, script: script}
	rec, _ := reconcile.NewReconciler(ops, nil, xnys{}, clk, []contracts.Job{pull, cand}, runner.WindowRule{}, nil)
	det, ok := rec.(runner.DetachedReconciler)
	if !ok {
		t.Fatal("the reconciler has no ReconcileDetached")
	}
	return &recomputeRig{clk: clk, ops: ops, cs: cs, cand: cand, rec: det}
}

// pass moves the clock to at, runs one ReconcileDetached pass of the day with every run inline and waits until
// every run and every dependent it started has returned.
func (r *recomputeRig) pass(t *testing.T, at string) {
	t.Helper()
	r.clk.Advance(utcAt(at).Sub(r.clk.Now()))
	spawn := func(_ string, run func(ctx context.Context)) { run(context.Background()) }
	if err := r.rec.ReconcileDetached(context.Background(), recDay, spawn); err != nil {
		t.Fatalf("pass at %s: %v", at, err)
	}
	synctest.Wait()
}

// sourceOf names the chain a set of candidate rows was computed from: "open" for the option_open quote of the day,
// "eod" for the option_eod chain of 12-02.
func sourceOf(t *testing.T, rows []store.Candidate) string {
	t.Helper()
	if len(rows) == 0 {
		t.Fatal("a run wrote no row")
	}
	var src []string
	for _, r := range rows {
		switch {
		case r.InstrumentID == openPutID && !strings.Contains(r.Marks, "eod_fallback"):
			src = append(src, "open")
		case r.InstrumentID == eodPutID:
			src = append(src, "eod")
		default:
			src = append(src, "unknown")
		}
	}
	slices.Sort(src)
	return strings.Join(slices.Compact(src), "+")
}

func writeSources(t *testing.T, writes [][]store.Candidate) []string {
	t.Helper()
	out := make([]string, 0, len(writes))
	for _, w := range writes {
		out = append(out, sourceOf(t, w))
	}
	return out
}

func TestOpenQuotesRecomputeCandidates(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		rig := newRecomputeRig(t, map[string][]contracts.ErrorKind{"US:XOM": {contracts.Permanent}})
		rig.pass(t, "2026-12-03T15:13:00Z")
		if got := rig.ops.runsOf(recDay, contracts.ExpectedKey{DatasetID: "option.open_quote", SubjectKey: "US:XOM"}); len(got) != 1 ||
			got[0].ErrorCode != "fault" {
			t.Fatalf("option_open XOM runs %+v, want one fault (permanent, no data fact) failure", got)
		}
		got := writeSources(t, rig.cs.writes())
		if !slices.Equal(got, []string{"eod", "open"}) {
			t.Fatalf("candidate writes from %v, want the backfill on eod then a second run on the option_open quotes", got)
		}
		if runs := rig.ops.runsOf(recDay, candKey); len(runs) != 2 || runs[1].Status != store.RunDone || runs[1].ErrorCode != "" {
			t.Fatalf("option_candidates runs %+v, want the backfill and one done re-run", runs)
		}
	})
}

func TestRecomputeRunsOnceAfterOpenEnds(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		rig := newRecomputeRig(t, map[string][]contracts.ErrorKind{"US:XOM": {contracts.Permanent}})
		rig.pass(t, "2026-12-03T15:13:00Z")
		if got := writeSources(t, rig.cs.writes()); !slices.Equal(got, []string{"eod", "open"}) {
			t.Fatalf("candidate writes from %v after option_open ended, want [eod open]", got)
		}
		// The re-run finished after option_open's terminal end: later passes do not run it again, also after the
		// window close (21:00Z) turns the failed XOM key into no_value, which brings no new open quote.
		for _, at := range []string{"2026-12-03T15:20:00Z", "2026-12-03T16:00:00Z", "2026-12-03T21:30:00Z"} {
			rig.pass(t, at)
		}
		if got := writeSources(t, rig.cs.writes()); !slices.Equal(got, []string{"eod", "open"}) {
			t.Fatalf("candidate writes from %v after more passes, want no third run", got)
		}
		if runs := rig.ops.runsOf(recDay, candKey); len(runs) != 2 {
			t.Fatalf("option_candidates runs %+v, want 2", runs)
		}
	})
}

func TestNoRecomputeWhileOpenRetryable(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		// XOM fails retryable once, inside the slot and run bound of option_open (14:35Z + 25m), then stores.
		rig := newRecomputeRig(t, map[string][]contracts.ErrorKind{"US:XOM": {contracts.Retryable}})
		rig.pass(t, "2026-12-03T14:50:00Z")
		if got := writeSources(t, rig.cs.writes()); !slices.Equal(got, []string{"eod"}) {
			t.Fatalf("candidate writes from %v while option_open may retry XOM, want only the backfill", got)
		}
		if runs := rig.ops.runsOf(recDay, candKey); len(runs) != 1 {
			t.Fatalf("option_candidates runs %+v while option_open may retry, want only the backfill", runs)
		}
		rig.pass(t, "2026-12-03T14:56:00Z")
		xom := rig.ops.runsOf(recDay, contracts.ExpectedKey{DatasetID: "option.open_quote", SubjectKey: "US:XOM"})
		if len(xom) != 2 || xom[1].ErrorCode != "" {
			t.Fatalf("option_open XOM runs %+v, want the retry to store", xom)
		}
		if got := writeSources(t, rig.cs.writes()); !slices.Equal(got, []string{"eod", "open"}) {
			t.Fatalf("candidate writes from %v once option_open stored every key, want [eod open]", got)
		}
	})
}
