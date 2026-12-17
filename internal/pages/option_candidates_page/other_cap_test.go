package option_candidates_page

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/andrewrong/optdesk/internal/store"
)

const (
	gateWide    = `[{"gate":"quote","status":"block","reason":"wide_spread"}]`
	gateNoBid   = `[{"gate":"quote","status":"block","reason":"no_bid"}]`
	gateTwo     = `[{"gate":"quote","status":"block","reason":"wide_spread"},{"gate":"quote","status":"block","reason":"no_bid"}]`
	summaryNote = "其余见个股页"
)

type outSummary struct {
	Total   int `json:"total"`
	Reasons []struct {
		Text  string `json:"text"`
		Count int    `json:"count"`
	} `json:"reasons"`
	Note string `json:"note"`
}

type otherPage struct {
	Groups []struct {
		Other        *outTable   `json:"other"`
		OtherSummary *outSummary `json:"other_summary"`
	} `json:"groups"`
}

func blockedRow(id int, gates, yield string) store.Candidate {
	c := cand("short_put", id, "blocked")
	c.Gates = gates
	c.AnnualizedYield = &yield
	return c
}

func buildOther(t *testing.T, rows []store.Candidate) ([]byte, otherPage) {
	t.Helper()
	b := buildBytes(t, cfg(fakeReader{rows: map[string][]store.Candidate{"2026-11-09/short_put": rows}}), buildDay)
	var p otherPage
	if err := json.Unmarshal(b, &p); err != nil {
		t.Fatal(err)
	}
	return b, p
}

// covers: A1
func TestOtherRowsCapped(t *testing.T) {
	t.Parallel()
	var rows []store.Candidate
	for i := range 50 { // yields 0.01 .. 0.50, one reason each
		rows = append(rows, blockedRow(i+1, gateWide, fmt.Sprintf("0.%02d", i+1)))
	}
	rows = append(rows, blockedRow(100, gateTwo, "0.99")) // two reasons: never shown
	_, p := buildOther(t, rows)
	o := p.Groups[0].Other
	if o == nil || len(o.Rows) != 30 {
		t.Fatalf("other rows = %v", o)
	}
	for i, r := range o.Rows { // instrument id 50 has the top yield, so ids run 50, 49, ... 21
		if want := fmt.Sprintf("cand-short_put-%d-%d", 50-i, i); r.ID != want {
			t.Fatalf("row %d = %s, want %s", i, r.ID, want)
		}
		if len(r.Reasons) != 1 {
			t.Fatalf("row %s has %d reasons", r.ID, len(r.Reasons))
		}
	}
}

// covers: A2
func TestOtherSummaryCounts(t *testing.T) {
	t.Parallel()
	var rows []store.Candidate
	for i := range 40 {
		rows = append(rows, blockedRow(i+1, gateWide, "0.10"))
	}
	for i := range 5 {
		rows = append(rows, blockedRow(100+i, gateNoBid, "0.10"))
	}
	_, p := buildOther(t, rows)
	s := p.Groups[0].OtherSummary
	if s == nil || s.Total != 45 || s.Note == "" {
		t.Fatalf("summary = %+v", s)
	}
	if len(s.Reasons) != 2 || s.Reasons[0].Text != "买卖价差过宽" || s.Reasons[0].Count != 40 ||
		s.Reasons[1].Text != "没有买价" || s.Reasons[1].Count != 5 {
		t.Fatalf("reasons = %+v", s.Reasons)
	}
}

// covers: A3
func TestPayloadShrinksWithoutBlockedRows(t *testing.T) {
	t.Parallel()
	var rows []store.Candidate
	for i := range 600 {
		rows = append(rows, blockedRow(i+1, gateWide, fmt.Sprintf("0.%03d", i%1000)))
	}
	rows = append(rows, cand("short_put", 9000, "ok"))
	b, _ := buildOther(t, rows)
	// one stored row is about 0.4 KB; 601 rows uncapped are well over 200 KB
	if len(b) > 60_000 {
		t.Fatalf("page is %d bytes", len(b))
	}
}
