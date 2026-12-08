package optionopen

import (
	"context"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
)

func noLast() []broker.Quote { return []broker.Quote{{Status: broker.StatusPartial}} }

//go:fix inline
func TestOpenSpotRetriesOnceAtGroupEnd(t *testing.T) { // covers: A1
	t.Parallel()
	b := newFake()
	b.under = func(n int) ([]broker.Quote, error) {
		if n == 0 {
			return noLast(), nil
		}
		return []broker.Quote{{Status: broker.StatusOK, Last: new(float64(101))}}, nil
	}
	r := newCore(b).Pull(context.Background(), []Target{target(1, 11, ClassAroundSpot, 95, Put), target(1, 12, ClassAroundSpot, 90, Put)})
	if b.underCalls != 2 {
		t.Errorf("underlying snapshots %d, want 2 (first and one retry)", b.underCalls)
	}
	for _, id := range []int{11, 12} {
		if p := rowOf(t, r, id).UnderlyingPrice; p == nil || *p != 101 {
			t.Errorf("row %d underlying price %v, want 101", id, p)
		}
	}
}

func TestOpenSpotFallsBackToMid(t *testing.T) { // covers: A2
	t.Parallel()
	ev := time.Date(2026, 12, 7, 9, 45, 0, 0, time.UTC)
	b := newFake()
	b.under = func(int) ([]broker.Quote, error) {
		return []broker.Quote{{Status: broker.StatusPartial, Bid: new(float64(100)), Ask: new(float64(101)), EventTs: &ev}}, nil
	}
	r := newCore(b).Pull(context.Background(), []Target{target(1, 11, ClassAroundSpot, 95, Put), target(1, 12, ClassAroundSpot, 90, Put)})
	for _, id := range []int{11, 12} {
		row := rowOf(t, r, id)
		if row.UnderlyingPrice == nil || *row.UnderlyingPrice != 100.5 {
			t.Errorf("row %d underlying price %v, want 100.5", id, row.UnderlyingPrice)
		}
		if row.UnderlyingEventTs == nil || !row.UnderlyingEventTs.Equal(ev) {
			t.Errorf("row %d event ts %v, want %v", id, row.UnderlyingEventTs, ev)
		}
	}
}

func TestOpenSpotNoPriceWhenQuoteInvalid(t *testing.T) { // covers: A3
	t.Parallel()
	for name, q := range map[string]broker.Quote{
		"zero bid":     {Status: broker.StatusPartial, Bid: new(float64(0)), Ask: new(float64(1))},
		"crossed":      {Status: broker.StatusPartial, Bid: new(float64(102)), Ask: new(float64(101))},
		"missing side": {Status: broker.StatusPartial, Bid: new(float64(100))},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := newFake()
			b.under = func(int) ([]broker.Quote, error) { return []broker.Quote{q}, nil }
			r := newCore(b).Pull(context.Background(), []Target{target(1, 11, ClassAroundSpot, 95, Put)})
			if row := rowOf(t, r, 11); row.UnderlyingPrice != nil || row.UnderlyingEventTs != nil {
				t.Errorf("underlying price %v ts %v, want none", row.UnderlyingPrice, row.UnderlyingEventTs)
			}
			if b.underCalls != 2 {
				t.Errorf("underlying snapshots %d, want 2", b.underCalls)
			}
		})
	}
}
