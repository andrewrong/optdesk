package computefigures

import (
	"context"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/compute/own"
	"github.com/andrewrong/optdesk/internal/compute/rules"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/reconcile"
	"github.com/andrewrong/optdesk/internal/store"
)

// The reconciler harness: the real reconciler (verdict logic included) over an in-memory ledger, a calendar
// of XNYS sessions and the real compute_figures job over the fakes of the other tests. Test files are outside
// the architecture rules, so this package's tests may import internal/runner/reconcile.

type noValueErr struct{}

func (noValueErr) Error() string             { return "no value" }
func (noValueErr) Kind() contracts.ErrorKind { return contracts.NoValue }

// sessionCalendar answers the sessions it was given; any other day is no session.
type sessionCalendar []clock.Session

func (c sessionCalendar) Session(_ context.Context, id string, day contracts.Day) (clock.Session, error) {
	for _, s := range c {
		if s.Day == day {
			return s, nil
		}
	}
	return clock.Session{CalendarID: id, Day: day}, nil
}

func (c sessionCalendar) NextSession(_ context.Context, _ string, day contracts.Day) (clock.Session, error) {
	for _, s := range c {
		if s.Day > day {
			return s, nil
		}
	}
	return clock.Session{}, noValueErr{}
}

// memLedger is an in-memory store.OpsLedger.
type memLedger struct {
	mu       sync.Mutex
	expected map[contracts.Day][]contracts.ExpectedKey
	hash     map[contracts.Day]string
	present  map[contracts.Day]map[contracts.ExpectedKey]store.PresentStatus
	windows  map[string]store.Window
	runs     map[contracts.Day][]store.Run
	cursor   store.Cursor
}

func newMemLedger() *memLedger {
	return &memLedger{expected: map[contracts.Day][]contracts.ExpectedKey{}, hash: map[contracts.Day]string{},
		present: map[contracts.Day]map[contracts.ExpectedKey]store.PresentStatus{}, windows: map[string]store.Window{},
		runs: map[contracts.Day][]store.Run{}}
}

func (l *memLedger) PutExpected(_ context.Context, d contracts.Day, h string, k []contracts.ExpectedKey) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.expected[d], l.hash[d] = k, h
	return nil
}

func (l *memLedger) Expected(_ context.Context, d contracts.Day) ([]contracts.ExpectedKey, string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.expected[d], l.hash[d], nil
}

func (l *memLedger) MarkPresent(_ context.Context, d contracts.Day, k contracts.ExpectedKey, s store.PresentStatus) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.present[d] == nil {
		l.present[d] = map[contracts.ExpectedKey]store.PresentStatus{}
	}
	l.present[d][k] = s
	return nil
}

func (l *memLedger) Present(_ context.Context, d contracts.Day) (map[contracts.ExpectedKey]store.PresentStatus, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := map[contracts.ExpectedKey]store.PresentStatus{}
	maps.Copy(out, l.present[d])
	return out, nil
}

func (l *memLedger) PutWindow(_ context.Context, w store.Window) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.windows[w.DatasetID+"|"+string(w.Day)] = w
	return nil
}

func (l *memLedger) Window(_ context.Context, id string, d contracts.Day) (store.Window, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if w, ok := l.windows[id+"|"+string(d)]; ok {
		return w, nil
	}
	return store.Window{}, noValueErr{}
}

func (l *memLedger) RecordRun(_ context.Context, r store.Run) error {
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

func (l *memLedger) Runs(_ context.Context, d contracts.Day) ([]store.Run, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]store.Run(nil), l.runs[d]...), nil
}

func (l *memLedger) SetCursor(_ context.Context, c store.Cursor) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.cursor = c
	return nil
}

func (l *memLedger) Cursor(context.Context) (store.Cursor, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cursor, nil
}

func (l *memLedger) Acquire(_ context.Context, owner string, ttl time.Duration) (store.Lease, error) {
	return store.Lease{Owner: owner, ExpiresAt: time.Time{}.Add(ttl)}, nil
}
func (l *memLedger) Release(context.Context, store.Lease) error { return nil }
func (l *memLedger) Close() error                               { return nil }

// runsOf are the run rows of the key on the day.
func (l *memLedger) runsOf(day contracts.Day, k contracts.ExpectedKey) []store.Run {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []store.Run
	for _, r := range l.runs[day] {
		if r.Key == k {
			out = append(out, r)
		}
	}
	return out
}

func (l *memLedger) markOf(day contracts.Day, k contracts.ExpectedKey) store.PresentStatus {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.present[day][k]
}

// recHarness is the reconciler over one compute_figures job.
type recHarness struct {
	led *memLedger
	clk *clockwork.FakeClock
	rec runner.Reconciler
	bf  runner.Backfiller
	job contracts.Job
}

// sessionOf is the XNYS session of day, closing at 21:00 UTC.
func sessionOf(day contracts.Day) clock.Session {
	t, _ := parseDay(day)
	return clock.Session{CalendarID: "XNYS", Day: day, IsSession: true,
		OpenAt: t.Add(14*time.Hour + 30*time.Minute), CloseAt: t.Add(21 * time.Hour)}
}

// newRecHarness builds the job over st and the reconciler over it, the clock at 21:30 UTC of dayD.
func newRecHarness(t *testing.T, st ComputeStores, days ...contracts.Day) *recHarness {
	t.Helper()
	return newRecHarnessAt(t, st, closeD.Add(30*time.Minute), days...)
}

// newRecHarnessAt is newRecHarness with the clock at now.
func newRecHarnessAt(t *testing.T, st ComputeStores, now time.Time, days ...contracts.Day) *recHarness {
	t.Helper()
	clk := clockwork.NewFakeClockAt(now)
	j, err := New(st, realFigs(), rules.New(), own.NewUnits(), own.NewSeriesOps(), clk)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	cal := sessionCalendar{}
	for _, d := range days {
		cal = append(cal, sessionOf(d))
	}
	led := newMemLedger()
	rule := runner.WindowRule{CalendarID: "XNYS", CloseOffset: 96 * time.Hour}
	rec, bf := reconcile.NewReconciler(led, nil, cal, clk, []contracts.Job{j}, rule, nil)
	return &recHarness{led: led, clk: clk, job: j, rec: rec, bf: bf}
}

func (h *recHarness) reconcile(t *testing.T, day contracts.Day) {
	t.Helper()
	if err := h.rec.Reconcile(context.Background(), day); err != nil {
		t.Fatalf("Reconcile %s: %v", day, err)
	}
}

func TestMissingInputKeyIsNotDoneThroughReconciler(t *testing.T) {
	t.Parallel()
	// covers: A1
	f := world()
	h := newRecHarness(t, f.rvStores(), dayD) // no closes at all: market.rv20 of SPX has no input
	h.reconcile(t, dayD)
	key := keyOf(rvName, kindUnderlying, "SPX")
	if got := reading(t, f, rvName, "underlying", "SPX"); got.State != "missing_input" {
		t.Fatalf("reading %+v, want the missing row kept for the page", got)
	}
	runs := h.led.runsOf(dayD, key)
	if len(runs) != 1 || runs[0].ErrorCode != string(contracts.Retryable) {
		t.Fatalf("runs %+v, want one run that ended with the retryable error", runs)
	}
	if mark := h.led.markOf(dayD, key); mark != "" {
		t.Fatalf("key marked %q, want it still open", mark)
	}
}

// lateBarsWorld is a world with two session days, d1 and d2, in the fake session store, the three index rv20 keys
// of d1 stored missing for want of bars, and d1's window closed since: only a later day's run can still reach d1.
func lateBarsWorld(t *testing.T, d1, d2 contracts.Day, between ...contracts.Day) (*fx, *fakeBars, *recHarness) {
	t.Helper()
	f := world()
	f.sessions = nil
	for _, d := range append([]contracts.Day{d1, d2}, between...) { // between: sessions of the fake session store only
		tm, _ := parseDay(d)
		f.addSession(d, true, tm.Add(14*time.Hour+30*time.Minute), tm.Add(21*time.Hour))
	}
	for _, row := range slices.Clone(f.eod[1]) { // SPY has option rows on d2 too, so its keys run there
		row.SessionDay = dateOf(d2)
		f.eod[1] = append(f.eod[1], row)
	}
	b := &fakeBars{}
	st := f.rvStores()
	st.PriceBars = b
	h := newRecHarness(t, st, d1, d2)
	h.reconcile(t, d1)
	// past the close of d1's window (96 h after the session close) and into the slot of d2
	next := closeD.Add(96*time.Hour + 30*time.Minute)
	if slot := sessionOf(d2).CloseAt.Add(30 * time.Minute); slot.After(next) {
		next = slot
	}
	h.clk.Advance(next.Sub(h.clk.Now()))
	return f, b, h
}

func rv20On(t *testing.T, f *fx, name string, day contracts.Day) contracts.ReadingRecord {
	t.Helper()
	rows, _ := f.LatestReadings(context.Background(), rvName, "underlying", name, day, day)
	if len(rows) != 1 {
		t.Fatalf("%s %s: %d readings, want 1", rvName, day, len(rows))
	}
	return rows[0]
}

func TestIndexRv20RecomputesThroughReconcilerWhenBarsArrive(t *testing.T) {
	t.Parallel()
	// covers: A2
	d1, d2 := dayD, shiftDay(dayD, 1)
	f, b, h := lateBarsWorld(t, d1, d2)
	for _, n := range []string{"SPX", "NDX", "RUT"} {
		if r := rv20On(t, f, n, d1); r.State != "missing_input" || r.Rev != 1 {
			t.Fatalf("%s before the bars: %+v, want missing at rev 1", n, r)
		}
	}
	for _, id := range []int64{11, 12, 13} {
		// the bars through d1 arrive after d1's window closed; d2's own bar is not in yet, so d2's key waits
		b.addFor(id, "trades", d1, alternating(30))
	}
	h.reconcile(t, d2)
	for _, n := range []string{"SPX", "NDX", "RUT"} {
		if r := rv20On(t, f, n, d1); r.State != "ok" || r.Rev != 2 {
			t.Fatalf("%s of %s after the bars: %+v, want ok at rev 2", n, d1, r)
		}
	}
}

func underOn(t *testing.T, f *fx, name, subj string, day contracts.Day) contracts.ReadingRecord {
	t.Helper()
	rows, _ := f.LatestReadings(context.Background(), name, "underlying", subj, day, day)
	if len(rows) != 1 {
		t.Fatalf("%s %s %s: %d readings, want 1", name, subj, day, len(rows))
	}
	return rows[0]
}

func TestIvRv20AndHv30RecomputeWhenInputsArrive(t *testing.T) {
	t.Parallel()
	// covers: A3
	d1, d2 := dayD, shiftDay(dayD, 1)
	f, b, h := lateBarsWorld(t, d1, d2)
	if r := underOn(t, f, hvName, "SPY", d1); r.State != "missing_input" || r.Rev != 1 {
		t.Fatalf("hv30 before the bars: %+v, want missing at rev 1", r)
	}
	if r := underOn(t, f, ivRvName, "SPX", d1); r.State != "missing_input" || r.Rev != 1 {
		t.Fatalf("iv_rv20 before the inputs: %+v, want missing at rev 1", r)
	}
	// after d1's window closed: the closes of SPY and SPX through d1 and the VIX point of d1 arrive
	b.addFor(1, "trades", d1, alternating(40))
	b.addFor(11, "trades", d1, alternating(30))
	f.addPoint("VIXCLS", d1, 20)
	h.reconcile(t, d2)
	if r := underOn(t, f, hvName, "SPY", d1); r.State != "ok" || r.Rev != 2 {
		t.Fatalf("hv30 after the bars: %+v, want ok at rev 2", r)
	}
	if r := underOn(t, f, rvName, "SPX", d1); r.State != "ok" || r.Rev != 2 {
		t.Fatalf("rv20 after the bars: %+v, want ok at rev 2", r)
	}
	if r := underOn(t, f, ivRvName, "SPX", d1); r.State != "ok" || r.Rev != 2 {
		t.Fatalf("iv_rv20 after its inputs: %+v, want ok at rev 2", r)
	}
}

// A reading that has been missing for more than five sessions is still recomputed when its input arrives.
func TestRecomputeReachesBackBeyondFiveSessions(t *testing.T) {
	t.Parallel()
	// covers: A4
	d1, d2 := dayD, shiftDay(dayD, 10)
	var between []contracts.Day
	for i := 2; i < 10; i++ {
		between = append(between, shiftDay(d1, i))
	}
	f, b, h := lateBarsWorld(t, d1, d2, between...)
	ratio := func() contracts.ReadingRecord {
		rows, _ := f.LatestReadings(context.Background(), "market.vix_term_ratio", "market", "VIXCLS", d1, d1)
		if len(rows) != 1 {
			t.Fatalf("vix_term_ratio %s: %d readings, want 1", d1, len(rows))
		}
		return rows[0]
	}
	if r := ratio(); r.State != "missing_input" || r.Rev != 1 {
		t.Fatalf("vix_term_ratio before the points: %+v, want missing at rev 1", r)
	}
	f.addPoint("VIXCLS", d1, 20) // ten calendar days, eight sessions later
	f.addPoint("VXVCLS", d1, 22)
	for _, id := range []int64{11, 12, 13} {
		b.addFor(id, "trades", d1, alternating(30))
	}
	h.reconcile(t, d2)
	if r := ratio(); r.State != "ok" || r.Rev != 2 {
		t.Fatalf("vix_term_ratio of %s after the points: %+v, want ok at rev 2", d1, r)
	}
	if r := underOn(t, f, rvName, "SPX", d1); r.State != "ok" || r.Rev != 2 {
		t.Fatalf("rv20 of %s after the bars: %+v, want ok at rev 2", d1, r)
	}
}

// An input that never arrives gives no ok reading and no endless retry: the reconciler's own cap (six retryable
// runs before the window close, one late run after it) ends the key, and the missing row is not revised.
func TestMissingInputRetriesStayWithinCap(t *testing.T) {
	t.Parallel()
	// covers: A5
	f := world()
	h := newRecHarness(t, f.rvStores(), dayD) // no closes at all
	key := keyOf(rvName, kindUnderlying, "SPX")
	for range 12 {
		h.reconcile(t, dayD)
	}
	before := len(h.led.runsOf(dayD, key))
	if before < 2 || before > 6 {
		t.Fatalf("%d runs before the window close, want a retry but no more than the cap of 6", before)
	}
	h.clk.Advance(120 * time.Hour) // past the close of the window
	for range 12 {
		h.reconcile(t, dayD)
	}
	if n := len(h.led.runsOf(dayD, key)); n > 7 {
		t.Fatalf("%d runs in all, want no more than 6 before the close and one late run", n)
	}
	r := rv20On(t, f, "SPX", dayD)
	if r.State == "ok" || r.Rev != 1 {
		t.Fatalf("reading %+v, want the missing row at rev 1 and no ok", r)
	}
}

// forceDays are the sessions from 2026-11-27 to 2026-12-04 (the XNYS sessions: no weekend, no holiday).
var forceDays = []contracts.Day{"2026-11-27", "2026-11-30", "2026-12-01", "2026-12-02", "2026-12-03", "2026-12-04"}

// backfillDoc is the runbook of the one-off backfill.
const backfillDoc = "../../../docs/deploy/compute-figures-backfill.md"

// The one-off backfill is the existing force backfill, once for each session day from 2026-11-27, for the job
// compute_figures; the runbook names the command, and the test runs the same call (BackfillWith with Force and the
// job, which is what `ot backfill --day D --job compute_figures --force` queues) for each day.
func TestForceBackfillCoversIndexRv20FromNov27(t *testing.T) {
	t.Parallel()
	// covers: A6
	doc, err := os.ReadFile(backfillDoc)
	if err != nil {
		t.Fatalf("the runbook: %v", err)
	}
	for _, want := range []string{"ot backfill --day", "--job compute_figures", "--force", "2026-11-27", "market.rv20", "market.iv_rv20"} {
		if !strings.Contains(string(doc), want) {
			t.Fatalf("%s does not mention %q", backfillDoc, want)
		}
	}

	f := world()
	f.sessions = nil
	last := forceDays[len(forceDays)-1]
	b := &fakeBars{}
	st := f.rvStores()
	st.PriceBars = b
	now := sessionOf(last).CloseAt.Add(30 * time.Minute)
	h := newRecHarnessAt(t, st, now, forceDays...)
	ctx := context.Background()
	planner := h.bf.(runner.DayPlanner)
	fb := h.bf.(runner.ForceBackfiller)
	datasets := []string{datasetReadings}
	for _, d := range forceDays { // the days as the old build stored them: every reading missing_input at rev 1
		if err := planner.PlanDay(ctx, d); err != nil {
			t.Fatalf("PlanDay %s: %v", d, err)
		}
		for _, name := range []string{rvName, ivRvName} {
			for _, p := range ivRvPairs {
				f.readings = append(f.readings, contracts.ReadingRecord{Name: name, SubjectKind: kindUnderlying, Subject: p[0],
					Day: dateOf(d), State: "missing_input", ReasonCode: new(1), Rev: 1, Origin: "compute_figures"})
			}
		}
	}
	for _, id := range []int64{11, 12, 13} {
		b.addFor(id, "trades", last, alternating(60))
	}
	for _, p := range ivRvPairs {
		for _, d := range forceDays {
			f.addPoint(p[1], d, 20)
		}
	}
	for _, d := range forceDays {
		res, err := fb.BackfillWith(ctx, d, datasets, runner.BackfillOptions{Job: "compute_figures", Force: true})
		if err != nil || res.Refused != "" {
			t.Fatalf("force backfill %s: refused %q err %v", d, res.Refused, err)
		}
	}
	for _, d := range forceDays {
		for _, p := range ivRvPairs {
			if r := rv20On(t, f, p[0], d); r.State != "ok" || r.Rev != 2 {
				t.Fatalf("rv20 %s %s after the force backfill: %+v, want ok at rev 2", p[0], d, r)
			}
			if r := underOn(t, f, ivRvName, p[0], d); r.State != "ok" || r.Rev != 2 {
				t.Fatalf("iv_rv20 %s %s after the force backfill: %+v, want ok at rev 2", p[0], d, r)
			}
		}
	}
}
