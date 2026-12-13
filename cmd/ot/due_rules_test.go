package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/shared"
	"github.com/pelletier/go-toml/v2"
)

// scheduledLocal is the local "HH:MM" of the first start of a job on the reference day, from its rules: a time
// anchor is the offset in its zone; a session anchor is the open or close of the calendar on the reference day
// (refDayCal) plus the offset, shown in the zone of the market. "" when the job has no slot on that day.
func scheduledLocal(t *testing.T, r runner.JobRules) string {
	t.Helper()
	if !r.Scheduled {
		return ""
	}
	if r.Anchor == shared.AnchorTime {
		return time.Time{}.Add(r.Offset).Format("15:04")
	}
	s, err := refDayCal{}.Session(t.Context(), r.Calendar, refDay)
	if err != nil {
		return ""
	}
	at := s.OpenAt
	if r.Anchor == shared.AnchorClose {
		at = s.CloseAt
	}
	zone := map[string]string{"XNYS": "America/New_York", "XTKS": "Asia/Tokyo"}[r.Calendar]
	loc, err := time.LoadLocation(zone)
	if err != nil {
		t.Fatalf("zone of %s: %v", r.Calendar, err)
	}
	return at.Add(r.Offset).In(loc).Format("15:04")
}

// The due time of every job the page shows one is the start the scheduler gets from the rules of the job on the
// reference weekday, in the zone the page carries.
func TestDataHealthDueFromJobRules(t *testing.T) {
	t.Parallel()
	// covers: A1
	// No-Red: the due times are unchanged by design (A5); this test ties them to the rules, which the old table matched.
	jobs := productionRuleJobs(t)
	shown := 0
	for _, d := range dataHealthJobs() {
		if d.DueAt == "" {
			continue
		}
		shown++
		j, ok := jobs[d.ID]
		if !ok {
			t.Errorf("%s shows %s and is not built", d.ID, d.DueAt)
			continue
		}
		if want := scheduledLocal(t, runner.RulesOf(j)); d.DueAt != want {
			t.Errorf("%s due %s, the rules give %s", d.ID, d.DueAt, want)
		}
	}
	if shown == 0 {
		t.Fatal("no job shows a due time")
	}
}

// marketJobBases are the jobs of marketJobs and the package of each.
var marketJobBases = map[string]string{
	"bars_refresh": "barsrefresh", "recon_bars": "reconbars", "iv_history": "ivhistory",
	"underlying_resolve": "underlyingresolve", "earnings_refresh": "earningsrefresh", "dividend_capture": "dividendcapture",
	"compute_figures": "computefigures", "position_marks": "positionmarks", "book_risk": "bookrisk", "data_check": "datacheck",
}

// The offset of a market instance is declared in marketJobs only: the job.toml of the ten jobs has none.
func TestMarketOffsetDeclaredOnce(t *testing.T) {
	t.Parallel()
	// covers: A2
	if len(marketJobBases) != len(marketJobs) {
		t.Fatalf("%d bases listed, marketJobs has %d", len(marketJobBases), len(marketJobs))
	}
	for base, pkg := range marketJobBases {
		if len(marketJobs[base]) == 0 {
			t.Errorf("%s is not in marketJobs", base)
		}
		for _, d := range marketJobs[base] {
			if d.offset <= 0 {
				t.Errorf("%s%s declares no offset", base, d.suffix)
			}
		}
		b, err := os.ReadFile(filepath.Join("..", "..", "internal", "jobs", pkg, "job.toml"))
		if err != nil {
			t.Fatal(err)
		}
		var m struct {
			Schedule map[string]any `toml:"schedule"`
		}
		if err := toml.Unmarshal(b, &m); err != nil {
			t.Fatalf("%s: %v", pkg, err)
		}
		if _, has := m.Schedule["offset"]; has {
			t.Errorf("%s/job.toml declares offset as well as marketJobs", pkg)
		}
	}
}
