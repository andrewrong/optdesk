//go:build pg

package main

import (
	"context"
	"strings"
	"testing"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/reconcile"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/ops"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
)

// The ledger below is built the way production builds it: openOpsLedger, then openLedgerWithReasons; no test double.
func TestStartupRepairThroughProductionLedgerUnmarksNoValuePg(t *testing.T) {
	// covers: A4
	ctx := context.Background()
	logs := stmtLogs(t)
	name := pgtest.NewDatabase(t, stmtRoles, "0002_series.sql", "0003_ops_ledger.sql", "0092_run_error_line.sql", "0019_account.sql")
	dsn := pgtest.ConnURL(t, name, "")
	d := deps{openLedger: openOpsLedger, openRuns: ops.OpenRuns}
	led, closeFn, err := openLedgerWithReasons(ctx, d, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeFn)
	day := contracts.Day("2026-12-02")
	if err := led.MarkPresent(ctx, day, stmtKey, store.StatusNoValue); err != nil { // no_value mark, no account.capture row
		t.Fatal(err)
	}
	if err := led.SetCursor(ctx, store.Cursor{Day: "2026-12-03"}); err != nil {
		t.Fatal(err)
	}
	job := &stmtJob{due: "23:00:00", count: stmtRowCount(t, name)} // not due yet: only the repair acts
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
		t.Errorf("the no_value mark of %v is still there: %v", stmtKey, present)
	}
	if out := logs.String(); !strings.Contains(out, "mark taken back") {
		t.Errorf("no 'mark taken back' line in the log:\n%s", out)
	}
}
