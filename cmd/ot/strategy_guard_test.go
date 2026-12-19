package main

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/strategyresult"
)

// newestRunResults is an in-memory results store: insert-only, Results returns the rows of the newest run.
type newestRunResults struct {
	mu   sync.Mutex
	rows []strategyresult.Row
}

func (m *newestRunResults) InsertResults(_ context.Context, rows []strategyresult.Row) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rows = append(m.rows, rows...)
	return len(rows), nil
}

func (m *newestRunResults) Results(_ context.Context, day contracts.Day, _ string) ([]strategyresult.Row, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var newest time.Time
	for _, r := range m.rows {
		if r.SessionDay == day && r.ComputedAt.After(newest) {
			newest = r.ComputedAt
		}
	}
	var out []strategyresult.Row
	for _, r := range m.rows {
		if r.SessionDay == day && r.ComputedAt.Equal(newest) {
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *newestRunResults) Close() error { return nil }

func rrow(ul int, key, run, status, facts string, rank int, at time.Time) strategyresult.Row {
	return strategyresult.Row{SessionDay: guardDay, RunID: run, Strategy: "short_put", Key: key, UnderlyingID: ul,
		Status: status, Checks: `[{"name":"quote","status":"` + status + `"}]`, Facts: facts, Rank: &rank, ComputedAt: at}
}

// guardedRig writes run r1 (all ok) and then run r2 in which underlying 1 loses its quotes, through the guard.
func guardedRig(t *testing.T, r2Underlying1Blocked bool) (*newestRunResults, []strategyresult.Row) {
	t.Helper()
	rig := newGuardRig()
	res := &newestRunResults{}
	gr := newGuardedResults(res, rig.g)
	ctx := context.Background()
	reason := ""
	if r2Underlying1Blocked {
		reason = "stale_quote"
	}
	rig.write(t, crow(1, 11, "", "r1", guardAt(0)), crow(1, 12, "", "r1", guardAt(0)), crow(2, 21, "", "r1", guardAt(0)), crow(2, 22, "", "r1", guardAt(0)))
	if _, err := gr.InsertResults(ctx, []strategyresult.Row{
		rrow(1, "11", "r1", "ok", `{"bid":"13.65"}`, 1, guardAt(0)), rrow(1, "12", "r1", "ok", `{"bid":"13.70"}`, 2, guardAt(0)),
		rrow(2, "21", "r1", "ok", `{"bid":"2.10"}`, 3, guardAt(0)), rrow(2, "22", "r1", "ok", `{"bid":"2.20"}`, 4, guardAt(0)),
	}); err != nil {
		t.Fatal(err)
	}
	rig.write(t, crow(1, 11, reason, "r2", guardAt(1)), crow(1, 12, reason, "r2", guardAt(1)),
		crow(2, 21, "", "r2", guardAt(1)), crow(2, 22, "", "r2", guardAt(1)))
	newStatus := "ok"
	if r2Underlying1Blocked {
		newStatus = "blocked"
	}
	if _, err := gr.InsertResults(ctx, []strategyresult.Row{
		rrow(2, "21", "r2", "ok", `{"bid":"2.15"}`, 1, guardAt(1)), rrow(2, "22", "r2", "ok", `{"bid":"2.25"}`, 2, guardAt(1)),
		rrow(1, "11", "r2", newStatus, `{"bid":"11.70"}`, 3, guardAt(1)), rrow(1, "12", "r2", newStatus, `{"bid":"11.80"}`, 4, guardAt(1)),
	}); err != nil {
		t.Fatal(err)
	}
	got, _ := res.Results(ctx, guardDay, "short_put")
	return res, got
}

// covers: A1
func TestStrategyResultFollowsGuard(t *testing.T) {
	t.Parallel()
	_, got := guardedRig(t, true)
	if len(got) != 4 {
		t.Fatalf("newest run has %d rows, want 4: %+v", len(got), got)
	}
	ranks := map[int]bool{}
	for _, r := range got {
		if r.RunID != "r2" || !r.ComputedAt.Equal(guardAt(1)) {
			t.Fatalf("row %s not in the new run: %+v", r.Key, r)
		}
		if r.Rank != nil {
			if ranks[*r.Rank] {
				t.Fatalf("duplicate rank %d", *r.Rank)
			}
			ranks[*r.Rank] = true
		}
		switch r.Key {
		case "11", "12":
			if r.Status != "ok" || r.Checks != `[{"name":"quote","status":"ok"}]` {
				t.Fatalf("kept row %s lost old status or checks: %+v", r.Key, r)
			}
			if want := map[string]string{"11": `{"bid":"13.65"}`, "12": `{"bid":"13.70"}`}[r.Key]; r.Facts != want {
				t.Fatalf("kept row %s facts %s, want %s", r.Key, r.Facts, want)
			}
		case "21", "22":
			if r.Facts != map[string]string{"21": `{"bid":"2.15"}`, "22": `{"bid":"2.25"}`}[r.Key] {
				t.Fatalf("new row %s was changed: %+v", r.Key, r)
			}
		}
	}
}

// covers: A2
func TestStrategyResultKeepsNewWhenNotGuarded(t *testing.T) {
	t.Parallel()
	_, got := guardedRig(t, false)
	if len(got) != 4 {
		t.Fatalf("newest run has %d rows, want 4", len(got))
	}
	for _, r := range got {
		if r.Key == "11" && (r.Facts != `{"bid":"11.70"}` || r.RunID != "r2") {
			t.Fatalf("new row was not written as it is: %+v", r)
		}
	}
}
