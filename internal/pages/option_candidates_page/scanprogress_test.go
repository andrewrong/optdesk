package option_candidates_page_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/option_candidates_page"
)

type scanEntry struct {
	Market   string  `json:"market"`
	Planned  int     `json:"planned"`
	Captured int     `json:"captured"`
	Percent  int     `json:"percent"`
	State    string  `json:"state"`
	Missing  int     `json:"missing"`
	Health   *string `json:"health"`
}

// scanProgressOf builds the page with the reader and returns the scan_progress entries and the raw page.
func scanProgressOf(t *testing.T, read func(context.Context) []option_candidates_page.ScanProgressRead) ([]scanEntry, map[string]json.RawMessage) {
	t.Helper()
	c := option_candidates_page.Config{RunID: "r", BuildID: "b", Scope: "s", Zone: time.UTC,
		Candidates: fakeCandidates{}, ScanProgress: read}
	out, err := option_candidates_page.Build(context.Background(), c, noSeries{}, contracts.Day("2026-01-02"),
		time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(out, &raw); err != nil {
		t.Fatal(err)
	}
	var entries []scanEntry
	if b, ok := raw["scan_progress"]; ok {
		if err := json.Unmarshal(b, &entries); err != nil {
			t.Fatal(err)
		}
	}
	return entries, raw
}

func fixedScan(rs ...option_candidates_page.ScanProgressRead) func(context.Context) []option_candidates_page.ScanProgressRead {
	return func(context.Context) []option_candidates_page.ScanProgressRead { return rs }
}

func TestScanProgressPayload(t *testing.T) {
	t.Parallel()
	// covers: A1
	got, _ := scanProgressOf(t, fixedScan(
		option_candidates_page.ScanProgressRead{Market: "us", Planned: 200, Captured: 50},
		option_candidates_page.ScanProgressRead{Market: "jp", Planned: 3, Captured: 1}))
	if len(got) != 2 {
		t.Fatalf("entries = %+v", got)
	}
	if got[0].Market != "us" || got[0].Planned != 200 || got[0].Captured != 50 || got[0].Percent != 25 {
		t.Fatalf("us = %+v", got[0])
	}
	if got[1].Market != "jp" || got[1].Planned != 3 || got[1].Captured != 1 || got[1].Percent != 33 {
		t.Fatalf("jp = %+v", got[1])
	}
}

func TestScanProgressRunning(t *testing.T) {
	t.Parallel()
	// covers: A2
	got, _ := scanProgressOf(t, fixedScan(option_candidates_page.ScanProgressRead{Market: "us", Planned: 10, Captured: 4, Running: true}))
	if len(got) != 1 || got[0].State != "scanning" || got[0].Missing != 0 {
		t.Fatalf("entries = %+v", got)
	}
}

func TestScanProgressEndedWithMissing(t *testing.T) {
	t.Parallel()
	// covers: A3
	got, _ := scanProgressOf(t, fixedScan(
		option_candidates_page.ScanProgressRead{Market: "us", Planned: 10, Captured: 7},
		option_candidates_page.ScanProgressRead{Market: "jp", Planned: 5, Captured: 5}))
	if len(got) != 2 || got[0].State != "ended" || got[0].Missing != 3 {
		t.Fatalf("us = %+v", got)
	}
	if got[1].State != "ended" || got[1].Missing != 0 {
		t.Fatalf("jp = %+v", got[1])
	}
}

func TestScanProgressNoPlanHidden(t *testing.T) {
	t.Parallel()
	// covers: A4
	got, _ := scanProgressOf(t, fixedScan(
		option_candidates_page.ScanProgressRead{Market: "us", Planned: 0, Captured: 0},
		option_candidates_page.ScanProgressRead{Market: "jp", Planned: 2, Captured: 1}))
	if len(got) != 1 || got[0].Market != "jp" {
		t.Fatalf("entries = %+v", got)
	}
	_, raw := scanProgressOf(t, fixedScan(option_candidates_page.ScanProgressRead{Market: "us"}))
	if _, ok := raw["scan_progress"]; ok {
		t.Fatalf("scan_progress present with no plan: %s", raw["scan_progress"])
	}
}
