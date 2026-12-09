//go:build pg

package ops

import (
	"context"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
)

// TestRunAndGapKeepErrorLine: a failed run stores its error code and first line; rd.capture_run_r1 and
// rd.job_gap_r1 carry them (the gap those of the latest failed run of its dataset and day), empty without a failure.
func TestRunAndGapKeepErrorLine(t *testing.T) {
	// covers: A1
	t.Parallel()
	name := newRunsDatabase(t)
	applyMigration(t, pgtest.ConnURL(t, name, ""), "0012_scheduler.sql")
	applyMigration(t, pgtest.ConnURL(t, name, ""), "0094_job_gap_error_view.sql")
	ctx := context.Background()
	led, err := Open(ctx, pgtest.ConnURL(t, name, "ot_runner"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = led.Close() })
	sl, err := OpenSchedulerLedger(ctx, pgtest.ConnURL(t, name, "ot_runner"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sl.Close() })
	fin := time.Date(2026, 11, 12, 21, 5, 0, 0, time.UTC)
	key := contracts.ExpectedKey{DatasetID: "obs.fx_rate", SubjectKey: "USDJPY"}
	failed := store.Run{ID: "2026-11-12/obs.fx_rate/USDJPY/1", Day: "2026-11-12", Key: key, Status: store.RunDone, FinishedAt: fin,
		ErrorCode: "fault", ErrorLine: `symbol "USD.JPY" of a JPY instrument has a dot`}
	clean := store.Run{ID: "2026-11-12/obs.series_point/DGS10/1", Day: "2026-11-12",
		Key: contracts.ExpectedKey{DatasetID: "obs.series_point", SubjectKey: "DGS10"}, Status: store.RunDone, FinishedAt: fin}
	for _, r := range []store.Run{failed, clean} {
		if err := led.RecordRun(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	for _, g := range []store.Gap{{DatasetID: "obs.fx_rate", Day: "2026-11-12", Reason: "expired"},
		{DatasetID: "obs.series_point", Day: "2026-11-12", Reason: "expired"}} {
		if err := sl.PutGap(ctx, g); err != nil {
			t.Fatal(err)
		}
	}
	rr, err := OpenRuns(ctx, pgtest.ConnURL(t, name, "ot_ro_pages"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rr.Close() })
	rows, err := rr.RunsOn(ctx, "2026-11-12")
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows %+v, %v", rows, err)
	}
	for _, r := range rows {
		want := ""
		if r.Dataset == "obs.fx_rate" {
			want = failed.ErrorLine
		}
		if r.ErrorLine != want {
			t.Errorf("run %s error line %q, want %q", r.Dataset, r.ErrorLine, want)
		}
	}
	gr, err := OpenGapReader(ctx, pgtest.ConnURL(t, name, "ot_ro_pages"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = gr.Close() })
	gaps, err := gr.OpenGaps(ctx)
	if err != nil || len(gaps) != 2 {
		t.Fatalf("gaps %+v, %v", gaps, err)
	}
	for _, g := range gaps {
		wantCode, wantLine := "", ""
		if g.DatasetID == "obs.fx_rate" {
			wantCode, wantLine = "fault", failed.ErrorLine
		}
		if g.ErrorCode != wantCode || g.ErrorLine != wantLine {
			t.Errorf("gap %s carries %q %q, want %q %q", g.DatasetID, g.ErrorCode, g.ErrorLine, wantCode, wantLine)
		}
	}
}
