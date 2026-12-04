package reconcile

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store"
)

// emptyJob is a job that opts into empty-run retry: its result is set by the test between rounds.
type emptyJob struct {
	*fakeJob
	limit int
	mu    sync.Mutex
	res   contracts.JobResult
	n     int // rows the real table holds, as UsableRows reports (-1: the job has no table reader)
	due   time.Time
}

func newEmptyJob(limit int) *emptyJob {
	return &emptyJob{fakeJob: &fakeJob{keys: []contracts.ExpectedKey{keyA}}, limit: limit, n: -1}
}

func (j *emptyJob) EmptyRetryCap() int { return j.limit }

func (j *emptyJob) Run(_ context.Context, _ contracts.Day, keys []contracts.ExpectedKey) contracts.JobResult {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.calls = append(j.calls, keys...)
	return j.res
}

func (j *emptyJob) set(res contracts.JobResult) {
	j.mu.Lock()
	j.res = res
	j.mu.Unlock()
}

func (j *emptyJob) runs() int {
	j.mu.Lock()
	defer j.mu.Unlock()
	return len(j.calls)
}

func emptyRec(led *fakeLedger, clk clockwork.Clock, job *emptyJob) *reconciler {
	return newReconciler(led, nil, oneDay(), clk, []contracts.Job{job}, runner.WindowRule{CalendarID: "XNYS"}, nil)
}

func TestEmptyRunLeavesKeyRetryable(t *testing.T) {
	t.Parallel()
	// covers: A1
	ctx := context.Background()
	clk := clockwork.NewFakeClockAt(utc("2026-11-04T22:00:00Z"))
	led := newLedger()
	led.cursor = store.Cursor{Day: "2026-11-03"}
	job := newEmptyJob(6)
	rec := emptyRec(led, clk, job)

	if err := rec.Reconcile(ctx, "2026-11-04"); err != nil {
		t.Fatal(err)
	}
	present, _ := led.Present(ctx, "2026-11-04")
	if _, marked := present[keyA]; marked {
		t.Fatalf("an empty run marked the key: %v", present)
	}

	clk.Advance(7 * time.Hour)
	job.set(contracts.JobResult{Returned: 2, Usable: 2})
	if err := rec.Reconcile(ctx, "2026-11-04"); err != nil {
		t.Fatal(err)
	}
	if job.runs() != 2 {
		t.Fatalf("job ran %d times, want the retry of the next round", job.runs())
	}
	present, _ = led.Present(ctx, "2026-11-04")
	if present[keyA] != store.StatusPresent {
		t.Fatalf("after rows the key is %q, want present", present[keyA])
	}
}

func (j *emptyJob) KeyDueAt(_, _ string) (time.Time, bool) { return j.due, !j.due.IsZero() }

func TestEarlyRunDoesNotMarkDone(t *testing.T) {
	t.Parallel()
	// covers: A2
	ctx := context.Background()
	due := utc("2026-11-05T11:00:00Z")
	clk := clockwork.NewFakeClockAt(due.Add(-time.Hour))
	led := newRkLedger()
	job := newEmptyJob(6)
	job.due = due
	job.set(contracts.JobResult{Returned: 3, Usable: 3}) // rows came back, but before the statement was due
	kr := NewKeyRunner(led, nil, clk)

	run, err := kr.RunKey(ctx, job, rkDay, keyA, 1, time.Time{}, clk.Now().Add(time.Hour), "")
	if err != nil {
		t.Fatal(err)
	}
	present, _ := led.Present(ctx, rkDay)
	if _, marked := present[keyA]; marked {
		t.Fatalf("a run before the due time marked the key: %v (run %+v)", present, run)
	}

	clk.Advance(2 * time.Hour)
	if _, err := kr.RunKey(ctx, job, rkDay, keyA, 2, time.Time{}, clk.Now().Add(time.Hour), ""); err != nil {
		t.Fatal(err)
	}
	present, _ = led.Present(ctx, rkDay)
	if present[keyA] != store.StatusPresent {
		t.Fatalf("after the due time the key is %q, want present", present[keyA])
	}
}

func TestEmptyRetryCapRecordsEmpty(t *testing.T) {
	t.Parallel()
	// covers: A4
	ctx := context.Background()
	clk := clockwork.NewFakeClockAt(utc("2026-11-04T22:00:00Z"))
	led := newLedger()
	led.cursor = store.Cursor{Day: "2026-11-03"}
	job := newEmptyJob(2) // the source is empty for the day: cap of two empty runs
	rec := emptyRec(led, clk, job)

	for round := 1; round <= 2; round++ {
		if err := rec.Reconcile(ctx, "2026-11-04"); err != nil {
			t.Fatal(err)
		}
		present, _ := led.Present(ctx, "2026-11-04")
		wantMarked := round == 2
		if _, marked := present[keyA]; marked != wantMarked {
			t.Fatalf("round %d: present = %v, want marked %v", round, present, wantMarked)
		}
		clk.Advance(7 * time.Hour)
	}
	present, _ := led.Present(ctx, "2026-11-04")
	if present[keyA] != store.StatusNoValue {
		t.Fatalf("at the cap the key is %q, want no_value (empty)", present[keyA])
	}
	runs, _ := led.Runs(ctx, "2026-11-04")
	if got := runs[len(runs)-1].ReasonCode; got != "empty" {
		t.Fatalf("last run reason %q, want empty", got)
	}
	if err := rec.Reconcile(ctx, "2026-11-04"); err != nil {
		t.Fatal(err)
	}
	if job.runs() != 2 {
		t.Fatalf("job ran %d times, want 2: no retry after the cap", job.runs())
	}
}

func TestUnmarkAndEmptyRetryLogged(t *testing.T) {
	t.Parallel()
	// covers: A5
	ctx := context.Background()
	due := utc("2026-11-05T11:00:00Z")
	tests := []struct {
		name   string
		now    time.Time
		res    contracts.JobResult
		reason string
	}{
		{"empty run", due.Add(time.Hour), contracts.JobResult{}, "reason=empty_run"},
		{"early run", due.Add(-time.Hour), contracts.JobResult{Returned: 1, Usable: 1}, "reason=early"},
	}
	t.Run("unmark", func(t *testing.T) { t.Parallel(); unmarkLogged(t) })
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			clk := clockwork.NewFakeClockAt(tc.now)
			kr, buf := newLogRunner(clk)
			job := newEmptyJob(6)
			job.due = due
			job.set(tc.res)
			if _, err := kr.RunKey(ctx, job, rkDay, keyA, 1, time.Time{}, clk.Now().Add(time.Hour), ""); err != nil {
				t.Fatal(err)
			}
			var line string
			for l := range strings.SplitSeq(buf.String(), "\n") {
				if strings.Contains(l, "retryable") {
					line = l
				}
			}
			for _, want := range []string{"level=INFO", "job=fake", "key=a", "day=2026-11-04", tc.reason} {
				if !strings.Contains(line, want) {
					t.Fatalf("log line %q lacks %q (all: %s)", line, want, buf.String())
				}
			}
		})
	}
}

// tableJob is an emptyJob that can count the rows its run stored, as the real table would.
type tableJob struct {
	*emptyJob
	rows int
}

func (j *tableJob) Run(ctx context.Context, day contracts.Day, keys []contracts.ExpectedKey) contracts.JobResult {
	res := j.emptyJob.Run(ctx, day, keys)
	j.mu.Lock()
	j.rows += res.Usable
	j.mu.Unlock()
	return res
}

func (j *tableJob) UsableRows(_ context.Context, _, _ string) (int, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.rows, nil
}

// unmarkLedger is a ledger that can take a mark back (the optional method of the real one).
type unmarkLedger struct{ *fakeLedger }

func (l unmarkLedger) UnmarkPresent(_ context.Context, d contracts.Day, k contracts.ExpectedKey) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.present[d], k)
	return nil
}

func TestStaleDoneMarkIsRepaired(t *testing.T) {
	t.Parallel()
	// covers: A3
	ctx := context.Background()
	clk := clockwork.NewFakeClockAt(utc("2026-11-05T22:00:00Z"))
	led := unmarkLedger{newLedger()}
	led.cursor = store.Cursor{Day: "2026-11-05"} // the walk is past 11-04
	led.present["2026-11-04"] = map[contracts.ExpectedKey]store.PresentStatus{keyA: store.StatusPresent}
	led.present["2026-11-05"] = map[contracts.ExpectedKey]store.PresentStatus{keyA: store.StatusPresent}
	job := &tableJob{emptyJob: newEmptyJob(6)}
	job.set(contracts.JobResult{Returned: 2, Usable: 2}) // what the source gives when asked again
	rec := emptyRec(led.fakeLedger, clk, job.emptyJob)
	rec.jobs = []contracts.Job{job}
	rec.ledger = led

	// the stored rows of both days are 0, although the marks say done
	if err := rec.Reconcile(ctx, "2026-11-05"); err != nil {
		t.Fatal(err)
	}
	if job.runs() == 0 {
		t.Fatal("the job did not collect again: the stale marks were not repaired")
	}
	for _, d := range []contracts.Day{"2026-11-04", "2026-11-05"} {
		present, _ := led.Present(ctx, d)
		if present[keyA] != store.StatusPresent {
			t.Fatalf("%s: key is %q after the repair run, want present", d, present[keyA])
		}
	}
	runs, _ := led.Runs(ctx, "2026-11-04")
	if len(runs) != 1 {
		t.Fatalf("11-04 has %d runs, want the one that re-collected", len(runs))
	}
	// the rows are there now: a second pass repairs nothing and runs nothing
	before := job.runs()
	if err := rec.Reconcile(ctx, "2026-11-05"); err != nil {
		t.Fatal(err)
	}
	if job.runs() != before {
		t.Fatalf("a day with rows ran again: %d runs, want %d", job.runs(), before)
	}
}

// unmarkLogged is the unmark case of TestUnmarkAndEmptyRetryLogged.
func unmarkLogged(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	clk := clockwork.NewFakeClockAt(utc("2026-11-05T22:00:00Z"))
	led := unmarkLedger{newLedger()}
	led.cursor = store.Cursor{Day: "2026-11-05"}
	led.present["2026-11-04"] = map[contracts.ExpectedKey]store.PresentStatus{keyA: store.StatusPresent}
	job := &tableJob{emptyJob: newEmptyJob(6)}
	job.set(contracts.JobResult{Returned: 2, Usable: 2})
	rec := emptyRec(led.fakeLedger, clk, job.emptyJob)
	rec.jobs = []contracts.Job{job}
	rec.ledger = led
	buf := &bytes.Buffer{}
	rec.log = slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelInfo}))

	if err := rec.Reconcile(ctx, "2026-11-05"); err != nil {
		t.Fatal(err)
	}
	var line string
	for l := range strings.SplitSeq(buf.String(), "\n") {
		if strings.Contains(l, "mark taken back") {
			line = l
		}
	}
	for _, want := range []string{"level=INFO", "job=fake", "key=a", "day=2026-11-04", "reason=empty"} {
		if !strings.Contains(line, want) {
			t.Fatalf("log line %q lacks %q (all: %s)", line, want, buf.String())
		}
	}
}
