package reconcile

import (
	"context"
	"testing"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// repairSetup is a ledger with the cursor at cursor and a no_value mark on each of days, a job whose table
// holds no rows, and a reconciler over them.
func repairSetup(cursor contracts.Day, days ...contracts.Day) (unmarkLedger, *tableJob, *reconciler) {
	led := unmarkLedger{newLedger()}
	led.cursor = store.Cursor{Day: cursor}
	for _, d := range days {
		led.present[d] = map[contracts.ExpectedKey]store.PresentStatus{keyA: store.StatusNoValue}
	}
	job := &tableJob{emptyJob: newEmptyJob(6)}
	job.set(contracts.JobResult{Returned: 2, Usable: 2})
	clk := clockwork.NewFakeClockAt(utc("2026-11-05T22:00:00Z"))
	rec := emptyRec(led.fakeLedger, clk, job.emptyJob)
	rec.jobs = []contracts.Job{job}
	rec.ledger = led
	return led, job, rec
}

func TestRepairUndoesNoValueMarkAfterCursor(t *testing.T) {
	t.Parallel()
	// covers: A3
	ctx := context.Background()
	led, _, rec := repairSetup("2026-11-03", "2026-11-04")
	if err := rec.repairStaleMarks(ctx, store.Cursor{Day: "2026-11-03"}, "2026-11-05"); err != nil {
		t.Fatal(err)
	}
	if present, _ := led.Present(ctx, "2026-11-04"); len(present) != 0 {
		t.Fatalf("marks after repair %v, want the no_value mark after the cursor taken back", present)
	}
}

func TestRepairNeverAdvancesCursor(t *testing.T) {
	t.Parallel()
	// covers: A4
	ctx := context.Background()
	led, _, rec := repairSetup("2026-11-03", "2026-11-05")
	if err := rec.repairStaleMarks(ctx, store.Cursor{Day: "2026-11-03"}, "2026-11-05"); err != nil {
		t.Fatal(err)
	}
	if present, _ := led.Present(ctx, "2026-11-05"); len(present) != 0 {
		t.Fatalf("marks after repair %v, want the mark taken back", present)
	}
	if cur, _ := led.Cursor(ctx); cur.Day != "2026-11-03" {
		t.Fatalf("cursor %q after repair, want 2026-11-03 (repair never moves it forward)", cur.Day)
	}
}

func TestRepairedKeyIsDispatchedOnStart(t *testing.T) {
	t.Parallel()
	// covers: A5
	ctx := context.Background()
	led, job, rec := repairSetup("2026-11-03", "2026-11-04")
	if err := rec.Reconcile(ctx, "2026-11-04"); err != nil {
		t.Fatal(err)
	}
	present, _ := led.Present(ctx, "2026-11-04")
	if job.runs() != 1 || present[keyA] != store.StatusPresent {
		t.Fatalf("runs %d present %v, want the repaired key run once and present", job.runs(), present)
	}
}
