//go:build pg

package main

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/reconcile"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/ops"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
)

var stmtKey = contracts.ExpectedKey{DatasetID: "account.capture", SubjectKey: "flex"}

var stmtRoles = []string{"ot_owner", "ot_runner", "ot_w_series_fred", "ot_ro_pages", "ot_w_account"}

func stmtDay(day string) time.Time {
	t, err := time.Parse(time.RFC3339, day)
	if err != nil {
		panic(err)
	}
	return t
}

// stmtCalendar makes every listed day a session of XNYS; it is the one fake here, a calendar holds no stored state.
type stmtCalendar []contracts.Day

func (c stmtCalendar) Session(_ context.Context, id string, day contracts.Day) (clock.Session, error) {
	for _, d := range c {
		if d == day {
			return clock.Session{CalendarID: id, Day: day, IsSession: true,
				OpenAt: stmtDay(string(day) + "T14:30:00Z"), CloseAt: stmtDay(string(day) + "T21:00:00Z")}, nil
		}
	}
	return clock.Session{CalendarID: id, Day: day}, nil
}

func (c stmtCalendar) NextSession(ctx context.Context, id string, day contracts.Day) (clock.Session, error) {
	for _, d := range c {
		if d > day {
			return c.Session(ctx, id, d)
		}
	}
	return clock.Session{}, stmtNoValue{}
}

type stmtNoValue struct{}

func (stmtNoValue) Error() string             { return "no value" }
func (stmtNoValue) Kind() contracts.ErrorKind { return contracts.NoValue }

// stmtJob is the statement_capture stand-in: one key a day that falls due at due, and a UsableRows that counts the
// ok rows of account.capture in the real table through count.
type stmtJob struct {
	due   string // time of day, UTC
	count func(day string) int
	mu    sync.Mutex
	runs  []contracts.Day
}

func (j *stmtJob) ID() string { return "statement_capture" }

func (j *stmtJob) Plan(context.Context, contracts.Day) ([]contracts.ExpectedKey, string, error) {
	return []contracts.ExpectedKey{stmtKey}, "p1", nil
}

func (j *stmtJob) Run(_ context.Context, day contracts.Day, _ []contracts.ExpectedKey) contracts.JobResult {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.runs = append(j.runs, day)
	return contracts.JobResult{}
}

func (j *stmtJob) KeyDueAt(day, _ string) (time.Time, bool) {
	return stmtDay(day + "T" + j.due + "Z"), true
}

func (j *stmtJob) UsableRows(_ context.Context, day, _ string) (int, error) { return j.count(day), nil }

func (j *stmtJob) ran() []contracts.Day {
	j.mu.Lock()
	defer j.mu.Unlock()
	return append([]contracts.Day(nil), j.runs...)
}

// stmtLogs makes the reconciler's default logger write to the returned buffer until the test ends. The default
// logger is process state, so the tests that use it do not run in parallel.
func stmtLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

func stmtRowCount(t *testing.T, name string) func(day string) int {
	t.Helper()
	c := pgtest.ConnAs(t, name)
	return func(day string) int {
		var n int
		err := c.QueryRow(context.Background(),
			`SELECT count(*) FROM account.capture WHERE status = 'ok' AND session_day = $1::date AND alias IN ('wife', 'daughter')`,
			day).Scan(&n)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
}

func TestRepairTakesBackStatementMark(t *testing.T) {
	// covers: A3
	ctx := context.Background()
	logs := stmtLogs(t)
	name := pgtest.NewDatabase(t, stmtRoles, "0002_series.sql", "0003_ops_ledger.sql", "0092_run_error_line.sql", "0019_account.sql")
	led, err := ops.Open(ctx, pgtest.ConnURL(t, name, ""))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = led.Close() })
	day := contracts.Day("2026-12-02")
	if err := led.MarkPresent(ctx, day, stmtKey, store.StatusPresent); err != nil { // marked done, no account.capture row
		t.Fatal(err)
	}
	if err := led.SetCursor(ctx, store.Cursor{Day: "2026-12-03"}); err != nil {
		t.Fatal(err)
	}
	// The key is not due yet at the clock below, so the turn after the repair leaves it alone.
	job := &stmtJob{due: "23:00:00", count: stmtRowCount(t, name)}
	clk := clockwork.NewFakeClockAt(stmtDay("2026-12-02T15:00:00Z"))
	rec := reconcile.NewWithRule(led, stmtCalendar{"2026-12-01", "2026-12-02", "2026-12-03"}, clk, []contracts.Job{job},
		runner.WindowRule{CalendarID: "XNYS"})
	if err := rec.Reconcile(ctx, "2026-12-03"); err != nil {
		t.Fatal(err)
	}
	present, err := led.Present(ctx, day)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := present[stmtKey]; ok {
		t.Errorf("the mark of %v is still there: %v", stmtKey, present)
	}
	if out := logs.String(); !strings.Contains(out, "mark taken back") || !strings.Contains(out, "dataset=account.capture") {
		t.Errorf("no 'mark taken back' line for account.capture in the log:\n%s", out)
	}
}

func TestMissingStatementKeyIsDispatched(t *testing.T) {
	// covers: A6
	ctx := context.Background()
	name := pgtest.NewDatabase(t, stmtRoles, "0002_series.sql", "0003_ops_ledger.sql", "0092_run_error_line.sql", "0019_account.sql")
	l, err := openLedgerWithPresence(ctx, pgtest.ConnURL(t, name, ""), ops.Open)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	l.(presenceLedgerCloser).pres.WithStatementAliases([]string{"wife", "daughter"})
	day := contracts.Day("2026-12-02")
	// An earlier run, before the due time, ended ok (as the 09:00 run of the stuck days did); no row was written.
	early := store.Run{
		ID: "2026-12-02|account.capture|flex|1", Day: day, Key: stmtKey, Status: store.RunDone,
		FinishedAt: stmtDay("2026-12-02T09:00:00Z"), ReturnedN: 1, UsableN: 1,
	}
	if err := l.RecordRun(ctx, early); err != nil {
		t.Fatal(err)
	}
	if err := l.SetCursor(ctx, store.Cursor{Day: "2026-12-01"}); err != nil {
		t.Fatal(err)
	}
	job := &stmtJob{due: "12:00:00", count: stmtRowCount(t, name)}
	clk := clockwork.NewFakeClockAt(stmtDay("2026-12-02T12:30:00Z")) // after the due time
	rec := reconcile.NewWithRule(l, stmtCalendar{"2026-12-01", "2026-12-02"}, clk, []contracts.Job{job},
		runner.WindowRule{CalendarID: "XNYS"})
	if err := rec.Reconcile(ctx, day); err != nil {
		t.Fatal(err)
	}
	if got := job.ran(); len(got) != 1 || got[0] != day {
		t.Fatalf("job runs %v, want one run of %s", got, day)
	}
}
