package main

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/jobs/datacheck"
)

func TestFileReportLogKeepsRecordsAcrossInstances(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "state", "daily_report.json")
	built := time.Date(2026, 11, 25, 23, 0, 0, 0, time.UTC)
	w := newFileReportLog(path)
	if err := w.Put(t.Context(), datacheck.ReportRecord{Market: "data_check", Day: "2026-11-25", BuiltAt: built, Reason: "send_failed"}); err != nil {
		t.Fatal(err)
	}
	if err := w.Put(t.Context(), datacheck.ReportRecord{Market: "data_check_jp", Day: "2026-11-25", BuiltAt: built, Sent: true}); err != nil {
		t.Fatal(err)
	}
	// another process: a new value over the same file
	r := newFileReportLog(path)
	got, ok, err := r.Get(t.Context(), "data_check", "2026-11-25")
	if err != nil || !ok || got.Sent || got.Reason != "send_failed" || !got.BuiltAt.Equal(built) {
		t.Fatalf("Get = %+v %v %v", got, ok, err)
	}
	if _, ok, _ := r.Get(t.Context(), "data_check", "2026-11-26"); ok {
		t.Fatal("a record of another day was found")
	}
	all, err := r.All()
	if err != nil || len(all) != 2 || all[0].Market != "data_check" {
		t.Fatalf("All = %+v %v", all, err)
	}
}
