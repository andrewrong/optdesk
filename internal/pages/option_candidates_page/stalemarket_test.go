package option_candidates_page

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/candidatecur"
)

func staleTextOf(t *testing.T, jpDayRows string) string {
	t.Helper()
	c, _ := jpConfig(t)
	c.Candidates = fakeReader{rows: map[string][]store.Candidate{string(usDay) + "/short_put": {cand("short_put", 1, "ok")}}}
	c.CandCur = &fakeCur{rows: map[string][]candidatecur.Row{jpDayRows + "/short_put/JPY": loadJPRows(t)}}
	vm, err := buildModel(context.Background(), c, nil, usDay, jpNow)
	if err != nil {
		t.Fatal(err)
	}
	if vm.Stale == nil {
		return ""
	}
	return vm.Stale.Text
}

func TestStaleTextNamesMarket(t *testing.T) {
	t.Parallel()
	// covers: A1
	got := staleTextOf(t, "2026-11-17")
	if want := "日股候选行是 2026-11-17，不是今天"; got != want {
		t.Fatalf("stale text = %q, want %q", got, want)
	}
}

func TestStaleTextAbsentWhenCurrent(t *testing.T) {
	t.Parallel()
	// covers: A2
	if got := staleTextOf(t, jpDay); got != "" {
		t.Fatalf("stale text = %q, want none", got)
	}
}
