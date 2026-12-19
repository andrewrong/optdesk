package main

import (
	"context"
	"sort"

	"github.com/andrewrong/optdesk/internal/store/strategyresult"
)

// guardedResults writes strategy results through inner and follows the conclusion of the candidate guard: for an
// underlying whose previous candidate rows were kept, the previous result rows are kept too (same values, new run id
// and computed_at, as carried does), so both stores say the same.
type guardedResults struct {
	resultStore
	g *candidateGuard
}

func newGuardedResults(inner resultStore, g *candidateGuard) guardedResults {
	return guardedResults{resultStore: inner, g: g}
}

func (w guardedResults) InsertResults(ctx context.Context, rows []strategyresult.Row) (int, error) {
	if len(rows) == 0 {
		return w.resultStore.InsertResults(ctx, rows)
	}
	first := rows[0]
	kept := w.g.keptUnderlyings(first.RunID)
	if len(kept) == 0 {
		return w.resultStore.InsertResults(ctx, rows)
	}
	prev, err := w.Results(ctx, first.SessionDay, first.Strategy)
	if err != nil {
		return w.resultStore.InsertResults(ctx, rows)
	}
	return w.resultStore.InsertResults(ctx, mergeKept(rows, prev, kept))
}

// mergeKept replaces the new rows of the kept underlyings by the previous rows (and adds those the new run lacks),
// then numbers the ranks of the whole run again, so no rank repeats.
func mergeKept(now, prev []strategyresult.Row, kept map[int]bool) []strategyresult.Row {
	first := now[0]
	var out []strategyresult.Row
	for _, r := range now {
		if !kept[r.UnderlyingID] {
			out = append(out, r)
		}
	}
	for _, r := range prev {
		if kept[r.UnderlyingID] {
			r.RunID, r.ComputedAt = first.RunID, first.ComputedAt
			out = append(out, r)
		}
	}
	var ranked []int
	for i, r := range out {
		if r.Rank != nil {
			ranked = append(ranked, i)
		}
	}
	sort.SliceStable(ranked, func(a, b int) bool { return *out[ranked[a]].Rank < *out[ranked[b]].Rank })
	for n, i := range ranked {
		v := n + 1
		out[i].Rank = &v
	}
	return out
}
