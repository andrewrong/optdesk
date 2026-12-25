package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/fillprogress"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

const wlHole = contracts.Day("2026-10-16")

func wlWithout(subject string, day contracts.Day) func(string, contracts.Day) bool {
	return func(s string, d contracts.Day) bool { return s == subject && d == day }
}

func TestAnsweredNoneNotAskedAfterRestartOrRecovery(t *testing.T) {
	t.Parallel()
	// covers: A3
	w := newWL(t, wlWithout(ivwKey, wlHole))
	w.history.lacks[wlHole] = true
	w.boot(t)
	if it := w.items.of(ivwData, ivwKey, wlHole); it.State != workitem.StateRetry || it.FirstNoneAt.IsZero() {
		t.Fatalf("item %+v, want waiting after the answer without data", it)
	}
	asked, requested := len(w.asked.all()), len(w.queue.requests())

	// Later days have values: the answer waits a day, not the four hours of a day that may not be published yet.
	w.clk.Advance(5 * time.Hour)
	w.boot(t)
	if err := w.host.recoverHistoryGaps(t.Context()); err != nil {
		t.Fatal(err)
	}
	w.turn(t)

	if got := w.asked.all()[asked:]; len(got) != 0 {
		t.Fatalf("asked again: %v", got)
	}
	if got := w.requestLines(requested); len(got) != 0 {
		t.Fatalf("requested again: %v", got)
	}
}

func TestStoredValueClosesItemOnStart(t *testing.T) {
	t.Parallel()
	// covers: A4
	w := newWL(t, nil)
	key := workitem.Key{DatasetID: ivwData, SubjectKey: ivwKey, Day: wlHole}
	// The value was stored and the process ended before the item was written.
	if _, err := w.items.Insert(t.Context(), []workitem.Item{{Key: key, State: workitem.StateRunning,
		NextTryAt: wlNow.Add(-time.Hour), Deadline: wlNow.Add(time.Hour)}}); err != nil {
		t.Fatal(err)
	}
	w.start(t)
	w.turn(t)

	if it := w.items.of(ivwData, ivwKey, wlHole); it.State != workitem.StateDone {
		t.Fatalf("item %+v, want done", it)
	}
	if got := w.asked.all(); len(got) != 0 {
		t.Fatalf("asked %v", got)
	}
}

func TestGateBlocksUnapprovedRun(t *testing.T) {
	t.Parallel()
	// covers: A5
	for name, tc := range map[string]struct{ job, dataset, subject string }{
		"a series":     {jobFredSeries, swDataset, "DGS10"},
		"a volatility": {jobIvHistory, ivwData, ivwKey},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWL(t, nil)
			w.start(t)

			res := w.run(t, tc.job, wlHole, tc.dataset, tc.subject)

			if got := w.asked.all(); len(got) != 0 {
				t.Fatalf("the source was asked %v", got)
			}
			if res.Err != nil || res.Usable != 1 {
				t.Fatalf("result %+v, want the stored value", res)
			}
			if log := w.log.String(); !strings.Contains(log, "level=WARN") || !strings.Contains(log, "blocked") ||
				!strings.Contains(log, tc.subject) {
				t.Fatalf("no warning of the blocked run:\n%s", log)
			}
		})
	}
}

func TestFredDailyRefreshRunsOnce(t *testing.T) {
	t.Parallel()
	// covers: A6
	w := newWL(t, nil)
	w.source.value = 2 // a revision of the stored points
	w.boot(t)
	revised := func() float64 {
		rows, err := w.series.SeriesPoints(t.Context(), "DFF", fwDue, fwDue)
		if err != nil || len(rows) != 1 {
			t.Fatalf("points %v, %v", rows, err)
		}
		return *rows[0].Value
	}
	if got := revised(); got != 2 {
		t.Fatalf("value %v after the refresh of the day, want the revision 2", got)
	}
	asked := len(w.asked.all())

	w.source.value = 3
	w.clk.Advance(time.Hour)
	w.boot(t)
	for _, series := range []string{"DFF", "WALCL"} {
		w.run(t, jobFredSeries, wlDay, swDataset, series)
	}

	if got := w.asked.all()[asked:]; len(got) != 0 {
		t.Fatalf("the refresh ran again: %v", got)
	}
	if got := revised(); got != 2 {
		t.Fatalf("value %v, want the points untouched", got)
	}
}

func TestTakeoverKeepsSkippedDays(t *testing.T) {
	t.Parallel()
	// covers: A7
	w := newWL(t, wlWithout("DGS10", wlHole))
	if err := w.progress.Put(t.Context(), []fillprogress.Progress{{DatasetID: swDataset, SubjectKey: "DGS10",
		StartDay: "2026-01-02", DoneThrough: fwDue, Skipped: []contracts.Day{wlHole}}}); err != nil {
		t.Fatal(err)
	}
	w.start(t)
	w.turn(t)
	w.clk.Advance(48 * time.Hour)
	w.turn(t)

	if it := w.items.of(swDataset, "DGS10", wlHole); it.State != workitem.StateConfirmedNone {
		t.Fatalf("item %+v, want confirmed none", it)
	}
	for _, r := range w.requestLines(0) {
		if strings.Contains(r, "DGS10") {
			t.Fatalf("the skipped day was requested: %v", r)
		}
	}
}

// A failed attempt waits an hour; a disconnected gateway counts nothing and is asked again when it is back.
func TestWorkLedgerFailureAndOutage(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		err      error
		attempts int
	}{
		"a failure": {err: wlError{}, attempts: 1},
		"an outage": {err: wlError{down: true}, attempts: 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWL(t, wlWithout(ivwKey, wlHole))
			w.history.fail = tc.err
			w.start(t)
			w.turn(t)
			it := w.items.of(ivwData, ivwKey, wlHole)
			if it.Attempts != tc.attempts || it.State == workitem.StateRunning || it.State == workitem.StateDone {
				t.Fatalf("item %+v, want %d attempts and open", it, tc.attempts)
			}
			requested := len(w.queue.requests())
			w.history.fail = nil
			if err := w.host.recoverHistoryGaps(t.Context()); err != nil {
				t.Fatal(err)
			}
			w.turn(t)
			want := []string{}
			if tc.attempts == 0 {
				want = []string{"iv_history " + string(wlHole) + " " + ivwKey}
			}
			if got := w.requestLines(requested); !slices.Equal(got, want) {
				t.Fatalf("requests after the recovery %v, want %v", got, want)
			}
		})
	}
}

// wlError is a broker error, one of a disconnected gateway when down is set.
type wlError struct{ down bool }

func (wlError) Error() string             { return "broker: bars: Unavailable" }
func (wlError) Kind() contracts.ErrorKind { return contracts.Retryable }
func (e wlError) SourceDown() bool        { return e.down }

// A daily series is expected on every weekday, also on a holiday of the exchange: its gap is asked for with the next
// session, which has its value already.
func TestOneMissingItemAsksOneOnAHoliday(t *testing.T) {
	t.Parallel()
	// covers: A2
	const holiday = contracts.Day("2026-09-07")
	w := newWL(t, wlWithout("DGS10", holiday))
	w.cal = wlHolidays{holiday: holiday}
	w.source.lacks[holiday] = true
	w.start(t)
	w.turn(t)

	if got := w.asked.all(); len(got) != 1 {
		t.Fatalf("the sources were asked %v, want once", got)
	}
	if it := w.items.of(swDataset, "DGS10", holiday); it.State != workitem.StateRetry || it.FirstNoneAt.IsZero() {
		t.Fatalf("item %+v, want waiting after the answer without data", it)
	}

	w.clk.Advance(time.Hour)
	w.turn(t)
	if got := w.asked.all(); len(got) != 1 {
		t.Fatalf("asked again within the day: %v", got)
	}

	w.clk.Advance(24 * time.Hour)
	w.turn(t)
	if it := w.items.of(swDataset, "DGS10", holiday); it.State != workitem.StateConfirmedNone {
		t.Fatalf("item %+v, want confirmed none", it)
	}
	if log := w.log.String(); strings.Contains(log, "blocked") {
		t.Fatalf("a run of the pass was blocked:\n%s", log)
	}
}

// The pass forces a request over a marked key. It waits in the queue over a restart and is not the owner's.
func TestAnsweredNoneNotAskedAfterRestartOrRecoveryByALeftoverRequest(t *testing.T) {
	t.Parallel()
	// covers: A3
	w := newWL(t, wlWithout(ivwKey, wlHole))
	w.history.lacks[wlHole] = true
	key := contracts.ExpectedKey{DatasetID: ivwData, SubjectKey: ivwKey}
	if err := w.ledger.MarkPresent(t.Context(), wlHole, key, store.StatusPresent); err != nil {
		t.Fatal(err)
	}
	w.start(t)
	w.host.workTurn(t.Context())
	if got := w.queue.requests(); !slices.ContainsFunc(got, func(r jobrequest.Request) bool {
		return r.JobID == jobIvHistory && r.Force
	}) {
		t.Fatalf("requests %+v, want a forced one of the pass", got)
	}
	// Another path asks first and is answered that there is nothing.
	w.run(t, jobIvHistory, wlHole, ivwData, ivwKey)
	asked := len(w.asked.all())

	w.clk.Advance(time.Minute)
	w.start(t)
	w.turn(t)

	if got := w.asked.all()[asked:]; len(got) != 0 {
		t.Fatalf("asked again: %v", got)
	}
}
