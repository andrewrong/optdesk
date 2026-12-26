package main

import (
	"context"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner/reconcile"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// The ledger alone decides the items of its jobs: what is done, whether the inputs are there, when to try again.

// oldJudge is the run ledger without a single mark of a daily bar, and a gap view that says every key is filled. It
// counts the reads of both.
type oldJudge struct {
	store.OpsLedger
	mu          sync.Mutex
	marks, gaps int
}

func (o *oldJudge) Present(ctx context.Context, day contracts.Day) (map[contracts.ExpectedKey]store.PresentStatus, error) {
	o.mu.Lock()
	o.marks++
	o.mu.Unlock()
	present, err := o.OpsLedger.Present(ctx, day)
	out := map[contracts.ExpectedKey]store.PresentStatus{}
	for k, v := range present {
		if k.DatasetID != barsDataset {
			out[k] = v
		}
	}
	return out, err
}

func (o *oldJudge) KeyStates(context.Context, contracts.Day) (map[contracts.ExpectedKey]reconcile.KeyState, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.gaps++
	return nil, nil
}

func (o *oldJudge) reads() (marks, gaps int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.marks, o.gaps
}

// barReads counts the reads of the daily bars of every subject, by range.
type barReads struct {
	observationSource
	mu   sync.Mutex
	read map[string]int
}

func (b *barReads) View(ctx context.Context, dataset, subject string, from, to completeness.ObservationDay) ([]completeness.Stored, error) {
	if dataset == barsDataset && subject == "" {
		b.mu.Lock()
		if b.read == nil {
			b.read = map[string]int{}
		}
		b.read[string(from)+".."+string(to)]++
		b.mu.Unlock()
	}
	return b.observationSource.View(ctx, dataset, subject, from, to)
}

func (b *barReads) total() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := 0
	for _, v := range b.read {
		n += v
	}
	return n
}

// lackingS1 is a world without the bar of S1 on the day of the run.
func lackingS1(t *testing.T) *cwWorld {
	t.Helper()
	return newCW(t, func(s string, d contracts.Day) bool { return s == "S1" && d == wlDay })
}

func (w *cwWorld) settle(t *testing.T, item workitem.Item) {
	t.Helper()
	if _, err := w.items.Insert(t.Context(), []workitem.Item{item}); err != nil {
		t.Fatal(err)
	}
}

func TestLedgerIsTheOnlyInputReadiness(t *testing.T) {
	t.Parallel()
	// covers: A1
	w := newCW(t, nil)
	old := &oldJudge{}
	w.marks = func(l store.OpsLedger) store.OpsLedger { old.OpsLedger = l; return old }
	w.gaps = old
	// The pull of the bar is done in the ledger; no mark says so, and the bars job brings none.
	w.barsFail = true
	for _, s := range []string{"S1", "S2"} {
		w.settle(t, workitem.Item{DatasetID: barsDataset, SubjectKey: s, Day: wlDay, State: workitem.StateDone})
	}
	w.start(t)

	if err := w.rec.Reconcile(t.Context(), wlDay); err != nil {
		t.Fatal(err)
	}

	if got := w.store.written(); !slices.Contains(got, cwHv30+"|S1 "+string(wlDay)) {
		t.Fatalf("hv30 of S1 not computed in the check; written %v", got)
	}
}

func TestInputItemSettledRunsOnlyItsWaiters(t *testing.T) {
	t.Parallel()
	// covers: A3
	w := lackingS1(t)
	w.boot(t)
	requests := len(w.queue.requests())

	// Two answers "no data" a day apart, and the pass finds a later day: the source has no such bar.
	now := w.clk.Now()
	bar := w.items.of(barsDataset, "S1", wlDay)
	bar.FirstNoneAt, bar.LastNoneAt = now.Add(-48*time.Hour), now.Add(-24*time.Hour)
	bar.State, bar.NextTryAt = workitem.StateRetry, now
	if err := w.items.Update(t.Context(), []workitem.Item{bar}); err != nil {
		t.Fatal(err)
	}
	w.store.setBar(1, addDays(wlDay, 1), "103")
	w.clk.Advance(26 * time.Hour)
	w.turn(t)

	if got := w.items.of(barsDataset, "S1", wlDay).State; got != workitem.StateConfirmedNone {
		t.Fatalf("bar item %q, want confirmed none", got)
	}
	var asked []string
	for _, line := range w.computeRequests(requests) {
		day, subjects, _ := strings.Cut(line, " ")
		if day == string(wlDay) {
			asked = append(asked, strings.Split(subjects, ",")...)
		}
	}
	if !slices.Contains(asked, cwHv30+"|underlying|S1") || slices.ContainsFunc(asked, func(s string) bool { return strings.HasSuffix(s, "|S2") }) {
		t.Fatalf("asked %v, want the waiters of the bar of S1 only", asked)
	}
}

func TestWaitingOnInputUsesNoAttempt(t *testing.T) {
	t.Parallel()
	// covers: A4
	w := lackingS1(t)
	w.boot(t)
	for _, wait := range []time.Duration{time.Hour, 4 * time.Hour, 24 * time.Hour, 24 * time.Hour} {
		w.clk.Advance(wait)
		w.turn(t)
	}

	// hv30 has no bar; vol_edge has no implied volatility. The job says both wait for an input.
	for _, name := range []string{cwHv30, "market.vol_edge"} {
		it := w.item(cwKey(name, "S1"))
		if it.State != workitem.StatePending || it.Attempts != 0 {
			t.Errorf("%s: item %q after %d attempts, want waiting without one", name, it.State, it.Attempts)
		}
	}
}

func TestRefusedLedgerRequestCountsAsAttempt(t *testing.T) {
	t.Parallel()
	// covers: A5
	const hole = contracts.Day("2026-12-22")
	w := newCW(t, func(s string, d contracts.Day) bool { return s == "S1" && d == hole })
	w.noBarsPlan = hole // the job refuses the day the ledger asks for: no_key
	w.boot(t)

	it := w.items.of(barsDataset, "S1", hole)
	if it.State != workitem.StateRetry || it.Attempts != 1 || !strings.Contains(it.SourceReply, "no_key") {
		t.Fatalf("item %+v, want one attempt with the reason", it)
	}
	for _, wait := range []time.Duration{time.Hour, 4 * time.Hour, 24 * time.Hour} {
		w.clk.Advance(wait)
		w.turn(t)
	}
	if it = w.items.of(barsDataset, "S1", hole); it.State != workitem.StateGivenUp || it.Attempts != 4 {
		t.Fatalf("item %+v, want given up", it)
	}
}

func TestFXItemOnNYSEHolidayIsPulled(t *testing.T) {
	t.Parallel()
	// covers: A6
	// The open item of the rate, as captured on the live ledger.
	captured := capturedRateItem(t)
	holiday := captured.Day
	w := newBW(t, nil)
	w.settle(t, captured)
	w.cal.usHoliday = holiday
	// The day is planned by the Tokyo jobs already, without the rate: a stored key stands for them.
	if err := w.ledger.PutExpected(t.Context(), holiday, "jp",
		[]contracts.ExpectedKey{{DatasetID: barsDataset, SubjectKey: fwSubject(fwConID)}}); err != nil {
		t.Fatal(err)
	}
	w.clk.Advance(time.Date(2026, 12, 26, 3, 0, 0, 0, time.UTC).Sub(w.clk.Now()))
	w.start(t)
	w.turn(t)

	if got := w.items.of(fxDataset, "USDJPY", holiday).State; got != workitem.StateDone {
		t.Fatalf("rate item %q, want done; requests %v", got, w.requestLines())
	}
}

// capturedRateItem is the row of obs.fx_rate in the captured rows of ops.work_item.
func capturedRateItem(t *testing.T) workitem.Item {
	t.Helper()
	raw, err := os.ReadFile("testdata/ledger_usdjpy_holiday.txt")
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.SplitSeq(string(raw), "\n") {
		f := strings.Split(line, "\t")
		if len(f) < 6 || f[0] != fxDataset || f[1] != "USDJPY" || f[3] != string(workitem.StatePending) {
			continue
		}
		attempts, err := strconv.Atoi(f[4])
		if err != nil {
			t.Fatal(err)
		}
		next, err := time.Parse("2006-01-02 15:04:05.999999-07", f[5])
		if err != nil {
			t.Fatal(err)
		}
		return workitem.Item{DatasetID: f[0], SubjectKey: f[1], Day: contracts.Day(f[2]), State: workitem.StatePending,
			Attempts: attempts, NextTryAt: next.UTC()}
	}
	t.Fatal("no open rate item in the sample")
	return workitem.Item{}
}

func (w *bwWorld) settle(t *testing.T, item workitem.Item) {
	t.Helper()
	if _, err := w.items.Insert(t.Context(), []workitem.Item{item}); err != nil {
		t.Fatal(err)
	}
}

func TestRestartWithSettledLedgerRunsNothing(t *testing.T) {
	t.Parallel()
	// covers: A7
	w := newCW(t, nil)
	reads := &barReads{}
	w.obs = func(s observationSource) observationSource { reads.observationSource = s; return reads }
	w.boot(t)
	w.clk.Advance(time.Minute)
	w.turn(t)
	read, calls, requests := reads.total(), w.figs.calls(), len(w.queue.requests())
	runs, err := w.ledger.Runs(t.Context(), wlDay)
	if err != nil {
		t.Fatal(err)
	}

	w.boot(t)

	after, err := w.ledger.Runs(t.Context(), wlDay)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(runs) || w.figs.calls() != calls || len(w.queue.requests()) != requests {
		t.Errorf("the restart ran: %d runs, %d computations, %d requests more", len(after)-len(runs),
			w.figs.calls()-calls, len(w.queue.requests())-requests)
	}
	if got := reads.total() - read; got != 0 {
		t.Errorf("the restart read the daily bars %d times", got)
	}
}

func TestLedgerJobsNeverReachOldJudgement(t *testing.T) {
	t.Parallel()
	// covers: A8
	w := lackingS1(t)
	old := &oldJudge{}
	w.marks = func(l store.OpsLedger) store.OpsLedger { old.OpsLedger = l; return old }
	w.gaps = old
	w.boot(t)
	for _, wait := range []time.Duration{time.Hour, 24 * time.Hour} {
		w.clk.Advance(wait)
		w.turn(t)
	}

	if marks, gaps := old.reads(); marks != 0 || gaps != 0 {
		t.Fatalf("read the marks %d times and the gap view %d times", marks, gaps)
	}
}

func TestPassReadsBarPresenceOnce(t *testing.T) {
	t.Parallel()
	// covers: A8
	lacking := []string{fwSubject(fwConID), fwSubject(fwConID + 1), fwSubject(fwConID + 2)}
	w := newBW(t, func(s string, d contracts.Day) bool { return d == fwDue && slices.Contains(lacking, s) })
	reads := &barReads{}
	w.obs = func(s observationSource) observationSource { reads.observationSource = s; return reads }
	w.start(t)

	if err := w.rec.Reconcile(t.Context(), fwDue); err != nil {
		t.Fatal(err)
	}

	for span, n := range reads.read {
		if n > 1 {
			t.Errorf("the bars of %s were read %d times in one check", span, n)
		}
	}
}
