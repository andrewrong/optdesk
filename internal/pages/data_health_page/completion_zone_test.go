package data_health_page

import (
	"encoding/json"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/compute/jobrunapi"
	"github.com/andrewrong/optdesk/internal/store/jobrun"
	"github.com/andrewrong/optdesk/internal/store/workitemapi"
)

// ownerZone is eight hours ahead of UTC.
var ownerZone = time.FixedZone("UTC+8", 8*3600)

// completionDoc is what the page prints of its times, as the next reader gets it.
type completionDoc struct {
	Updated    string `json:"updated"`
	Categories []struct {
		Open []OpenItem `json:"open"`
	} `json:"categories"`
}

func zonedCompletion(t *testing.T, in Input) completionDoc {
	t.Helper()
	b, err := Build(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Completion *completionDoc `json:"completion"`
	}
	if err := json.Unmarshal(b, &doc); err != nil || doc.Completion == nil {
		t.Fatalf("no completion block: %v %s", err, b)
	}
	return *doc.Completion
}

func TestCompletionUpdatedInOwnerZone(t *testing.T) {
	t.Parallel()
	// covers: A1
	got := zonedCompletion(t, Input{Now: time.Date(2026, 12, 26, 3, 0, 0, 0, time.UTC), Today: "2026-12-25",
		Cov: cCov{}, Jobs: completionJobs(), Work: cWork{}, OptionOpen: cRuns(nil), Zone: ownerZone})
	if got.Updated != "12-26 11:00" {
		t.Fatalf("updated %q, want 12-26 11:00", got.Updated)
	}
}

func TestCompletionNextTryInOwnerZone(t *testing.T) {
	t.Parallel()
	// covers: A2
	work := cWork{
		ledgerItem("obs.price_bar", "sym:WDC", workitemapi.StateRetry, 2, time.Date(2026, 12, 26, 2, 48, 0, 0, time.UTC)),
		// 20:30 UTC is already the next day for the owner.
		ledgerItem("obs.fx_rate", "USDJPY", workitemapi.StateRetry, 1, time.Date(2026, 12, 25, 20, 30, 0, 0, time.UTC)),
	}
	got := zonedCompletion(t, Input{Now: completionNow, Today: "2026-12-25", Cov: cCov{}, Jobs: completionJobs(),
		Work: work, OptionOpen: cRuns(nil), Zone: ownerZone})
	next := map[string]string{}
	for _, c := range got.Categories {
		for _, it := range c.Open {
			next[it.Subject] = it.NextTry
		}
	}
	want := map[string]string{"sym:WDC": "12-26 10:48", "USDJPY": "12-26 04:30"}
	if !maps.Equal(next, want) {
		t.Fatalf("next try %v, want %v", next, want)
	}
}

func TestRecordsTimesInOwnerZone(t *testing.T) {
	t.Parallel()
	// covers: A4
	started := time.Date(2026, 11, 17, 20, 2, 0, 0, time.UTC)
	b, err := Build(t.Context(), Input{Now: started.Add(time.Hour), Today: "2026-11-17", Zone: ownerZone,
		Runs: fakeRunReader{open: []jobrun.JobRun{{ID: "r1", JobID: "j", StartedAt: started}}},
		Figures: func(time.Time, []jobrunapi.Input, []jobrunapi.Usual) []jobrunapi.Figure {
			return []jobrunapi.Figure{{JobID: "j", ElapsedMinutes: 60, KeysDone: 1, KeysTotal: 2}}
		},
		Gateways: []GatewayInput{{Name: "a", Answered: true, State: "down", Since: started}}})
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Running  []runningVM `json:"running"`
		Gateways []GatewayVM `json:"gateways"`
	}
	if err := json.Unmarshal(b, &doc); err != nil || len(doc.Running) != 1 || len(doc.Gateways) != 1 {
		t.Fatalf("page: %v %s", err, b)
	}
	want := "j; 开始于 04:02 (started 04:02); 已完成 1 / 2 (done 1 / 2); 跑了 60 分钟，没有历史 (ran 60 minutes, no history)"
	if got := doc.Running[0].Line; got != want {
		t.Errorf("line %q, want %q", got, want)
	}
	if got, want := doc.Gateways[0].SinceText, "无连接自 2026-11-18T04:02:00+08:00"; got != want {
		t.Errorf("since_text %q, want %q", got, want)
	}
}

func TestDataCheckNoteInOwnerZone(t *testing.T) {
	t.Parallel()
	// covers: A4
	in := input(&fakeReader{sessions: weekdays("XNYS")}, nil, nil)
	// The run of twoFindings ended at 2026-03-10 09:00 UTC.
	in.Checks, in.Zone = fakeChecks{run: twoFindings}, ownerZone
	b, err := Build(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	var doc checkDoc
	if err := json.Unmarshal(b, &doc); err != nil || doc.DataCheck == nil {
		t.Fatalf("page: %v %s", err, b)
	}
	note := doc.DataCheck.Note
	if !strings.Contains(note, "完成时间 03-10 17:00；") || strings.Contains(note, "09:00") {
		t.Fatalf("note %q", note)
	}
}
