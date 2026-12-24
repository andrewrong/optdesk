//go:build pg

package optionopenpg

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
)

// Underlyings whose latest plan times differ, each with older plans, return only their latest plan, ordered by
// underlying, rank and instrument. The old plan of underlying 1 is at the latest time of underlying 2, so a latest time
// must match on the underlying too.
func TestPlanReturnsLatestPerUnderlyingPG(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, err := Open(ctx, pgtest.ConnURL(t, newDatabase(t), "ot_w_option_open"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	t0 := time.Date(2026, 11, 11, 13, 45, 0, 0, time.UTC)
	item := func(plan, und, inst, rank, minute int) contracts.OptionOpenItem {
		return contracts.OptionOpenItem{
			SessionDay: day("2026-11-11"), Slot: "0945", UnderlyingID: und, InstrumentID: inst, Rank: rank,
			PlanID:    "00000000-0000-4000-8000-00000000000" + string(rune('0'+plan)),
			PlannedAt: t0.Add(time.Duration(minute) * time.Minute), Class: "puts", PlannedSpot: 100, Sigma: 0.3,
			SigmaSource: "default",
		}
	}
	otherSlot := item(7, 1, 11, 0, 9)
	otherSlot.Slot = "1000"
	otherDay := item(8, 2, 12, 0, 9)
	otherDay.SessionDay = day("2026-11-10")
	if err := s.PutPlan(ctx, []contracts.OptionOpenItem{
		item(1, 1, 2, 0, 1), item(2, 1, 3, 0, 2), item(3, 1, 6, 1, 3), item(3, 1, 5, 0, 3), item(3, 1, 4, 1, 3),
		item(4, 2, 7, 0, 0), item(5, 2, 9, 0, 1), item(5, 2, 8, 0, 1),
		item(6, 3, 10, 0, 0), otherSlot, otherDay,
	}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		ids  []int64
		want []int
	}{
		{"all", nil, []int{5, 4, 6, 8, 9, 10}},
		{"some", []int64{3, 2}, []int{8, 9, 10}},
	} {
		items, err := s.Plan(ctx, "2026-11-11", "0945", tc.ids...)
		if err != nil {
			t.Fatal(err)
		}
		var got []int
		for _, it := range items {
			got = append(got, it.InstrumentID)
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: instruments %v, want %v", tc.name, got, tc.want)
		}
	}
}
