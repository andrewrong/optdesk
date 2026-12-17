package structures_page_test

import (
	"context"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// stubCandidates holds rows by day and kind; a day or kind without rows is an empty answer.
type stubCandidates struct {
	rows map[contracts.Day][]store.Candidate
	days []contracts.Day // days asked, to see that only the opening day is read
}

func (s *stubCandidates) Candidates(_ context.Context, day contracts.Day, kind string) ([]store.Candidate, error) {
	s.days = append(s.days, day)
	out := []store.Candidate{}
	for _, c := range s.rows[day] {
		if c.Kind == kind {
			out = append(out, c)
		}
	}
	return out, nil
}

// shortPut310 is the stored judgment of the short 310 put of MSFT expiring 2026-12-18 (stock instrument 88).
func shortPut310(status, gates string) store.Candidate {
	return store.Candidate{
		SessionDay: "2026-11-09", RunID: "r1", Kind: "short_put", InstrumentID: 2, UnderlyingID: 88,
		Expiry: "2026-12-18", Right: "put", Strike: "310", Status: status, Gates: gates,
		AnnualizedYield: new("0.123"), Delta: new("-0.25"), Iv: new("0.35"), Spot: new("320"), Rank: new(3),
	}
}

// openCandidatesOf builds the detail of the spread with its short leg opened on opened and returns the items
// of the open_candidates block.
func openCandidatesOf(t *testing.T, opened contracts.Day, rows ...store.Candidate) []any {
	t.Helper()
	fx := readFixture(t, "detail_spread")
	for i := range fx.Positions {
		fx.Positions[i].OpenedOn = opened
	}
	cands := &stubCandidates{rows: map[contracts.Day][]store.Candidate{}}
	for _, r := range rows {
		cands.rows[r.SessionDay] = append(cands.rows[r.SessionDay], r)
	}
	c := fx.config(true)
	c.Candidates = cands
	m := buildWith(t, c, spreadID)
	validate(t, "open candidates", m)
	blk := obj(t, m["open_candidates"])
	return list(t, blk["items"])
}

func textOf(t *testing.T, items []any) string {
	t.Helper()
	if len(items) != 1 {
		t.Fatalf("items = %v, want one (the short leg)", items)
	}
	return obj(t, items[0])["text"].(string)
}

func TestDetailOpenCandidateOk(t *testing.T) {
	t.Parallel()
	// covers: A1
	txt := textOf(t, openCandidatesOf(t, "2026-11-09", shortPut310("ok", `[{"gate":"events","status":"pass","reason":""}]`)))
	for _, want := range []string{"通过", "12.3%", "-0.25", "35.0%", "$320.00", "排名 3"} {
		if !strings.Contains(txt, want) {
			t.Errorf("text %q lacks %q", txt, want)
		}
	}
}

func TestDetailOpenCandidateBlocked(t *testing.T) {
	t.Parallel()
	// covers: A1
	gates := `[{"gate":"funding","status":"pass","reason":""},{"gate":"events","status":"block","reason":"earnings_before_expiry"}]`
	txt := textOf(t, openCandidatesOf(t, "2026-11-09", shortPut310("blocked", gates)))
	for _, want := range []string{"被阻挡", "财报"} {
		if !strings.Contains(txt, want) {
			t.Errorf("text %q lacks %q", txt, want)
		}
	}
	if strings.Contains(txt, "earnings_before_expiry") {
		t.Errorf("text %q shows the stored reason code", txt)
	}
}

func TestDetailOpenCandidateMissing(t *testing.T) {
	t.Parallel()
	// covers: A2
	other := shortPut310("ok", "[]")
	other.Strike = "305" // another contract on the same day
	txt := textOf(t, openCandidatesOf(t, "2026-11-09", other))
	if !strings.Contains(txt, "开仓当天不在候选中") {
		t.Errorf("text = %q", txt)
	}
}

func TestDetailOpenBeforeRecords(t *testing.T) {
	t.Parallel()
	// covers: A3
	txt := textOf(t, openCandidatesOf(t, "2026-10-19"))
	if !strings.Contains(txt, "开仓早于候选记录") {
		t.Errorf("text = %q", txt)
	}
}

func TestDetailWithoutCandidateReaderHasNoBlock(t *testing.T) {
	t.Parallel()
	m := readFixture(t, "detail_spread").build(t, spreadID, true)
	if _, ok := m["open_candidates"]; ok {
		t.Errorf("open_candidates written without a reader: %v", m["open_candidates"])
	}
}
