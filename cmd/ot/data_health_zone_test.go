package main

import (
	"net/http"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/store/coverage"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

func TestDataHealthSiteUsesOwnerZone(t *testing.T) {
	t.Parallel()
	// covers: A3
	a, _ := testApp(t, "OT_PG_DSN_PAGES=postgres://pages\n")
	a.profile.Zone = time.FixedZone("UTC+8", 8*3600)
	cov := fakeCoverage{cells: []coverage.Cell{{Day: "2026-11-13", Dataset: "obs.fx_rate", Keys: 2, OK: 2}}}
	work := &compWork{items: []workitem.Item{{DatasetID: "obs.fx_rate", SubjectKey: "USDJPY", Day: "2026-11-13",
		State: workitem.StateRetry, Attempts: 1, NextTryAt: dataHealthDay().Add(time.Hour)}}}

	code, body := dataHealthGet(t, a, compReaders(t, a, cov, work))
	if code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	validateDataHealth(t, body)
	got := completionJSON(t, body)
	// The page is built at 2026-11-13 20:00 UTC and the retry is an hour later.
	if got == nil || got.Updated != "11-14 04:00" || len(got.Categories[0].Open) != 1 ||
		got.Categories[0].Open[0].NextTry != "11-14 05:00" {
		t.Fatalf("completion %+v", got)
	}
}
