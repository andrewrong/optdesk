//go:build pg

package reconcile

import (
	"context"
	"testing"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/ops"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
)

// TestRepairUndoesNoValueMarkBehindCursorPg runs the start repair over the real ops ledger: the cursor is behind a
// no_value mark whose key has no row, and after Reconcile the key is missing again, dispatched and present.
func TestRepairUndoesNoValueMarkBehindCursorPg(t *testing.T) {
	t.Parallel()
	// covers: A6
	ctx := context.Background()
	migrations := []string{"0002_series.sql", "0003_ops_ledger.sql", "0092_run_error_line.sql"}
	name := pgtest.NewDatabase(t, pgtest.RolesForMigrations(t, migrations...), migrations...)
	led, err := ops.Open(ctx, pgtest.ConnURL(t, name, "ot_runner"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = led.Close() })

	job := &tableJob{emptyJob: newEmptyJob(6)}
	job.set(contracts.JobResult{Returned: 2, Usable: 2})
	day := contracts.Day("2026-11-04")
	if err := led.PutExpected(ctx, day, "h", []contracts.ExpectedKey{keyA}); err != nil {
		t.Fatal(err)
	}
	if err := led.MarkPresent(ctx, day, keyA, store.StatusNoValue); err != nil {
		t.Fatal(err)
	}
	if err := led.SetCursor(ctx, store.Cursor{Day: "2026-11-03"}); err != nil {
		t.Fatal(err)
	}
	clk := clockwork.NewFakeClockAt(utc("2026-11-05T22:00:00Z"))
	rec := newReconciler(led, nil, oneDay(), clk, []contracts.Job{job}, runner.WindowRule{CalendarID: "XNYS"}, nil)

	if err := rec.Reconcile(ctx, day); err != nil {
		t.Fatal(err)
	}
	present, err := led.Present(ctx, day)
	if err != nil {
		t.Fatal(err)
	}
	if job.runs() != 1 || present[keyA] != store.StatusPresent {
		t.Fatalf("runs %d present %v, want the key dispatched once and present", job.runs(), present)
	}
}
