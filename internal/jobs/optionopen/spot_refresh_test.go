package optionopen

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
)

func spotAt(p float64, ts time.Time) []broker.Quote {
	return []broker.Quote{{Status: broker.StatusOK, Last: &p, EventTs: &ts}}
}

func TestSpotRefreshedPerUnderlying(t *testing.T) { // covers: A1
	t.Parallel()
	t0 := time.Date(2026, 12, 18, 14, 36, 7, 0, time.UTC)
	t1 := t0.Add(3 * time.Minute)
	b := newFake()
	b.under = func(n int) ([]broker.Quote, error) {
		switch {
		case n == 0:
			return spotAt(443.275, t0), nil // the stale one the plan is made from
		case len(b.optCalls) == 0:
			return spotAt(446.34, t1), nil // taken as the batch starts, before any option is asked
		}
		return spotAt(450, t1.Add(time.Minute)), nil // after the options: not what the rows carry
	}
	r := newCore(b).Pull(context.Background(), []Target{target(1, 11, ClassAroundSpot, 95, Put), target(1, 12, ClassAroundSpot, 90, Put)})
	for _, id := range []int{11, 12} {
		row := rowOf(t, r, id)
		if row.UnderlyingPrice == nil || *row.UnderlyingPrice != 446.34 {
			t.Errorf("row %d underlying price %v, want 446.34", id, deref(row.UnderlyingPrice))
		}
		if row.UnderlyingEventTs == nil || !row.UnderlyingEventTs.Equal(t1) {
			t.Errorf("row %d event ts %v, want %v", id, row.UnderlyingEventTs, t1)
		}
	}
}

func TestSpotRefreshFailureKeepsOldStamp(t *testing.T) { // covers: A2
	t.Parallel()
	t0 := time.Date(2026, 12, 18, 14, 36, 7, 0, time.UTC)
	b := newFake()
	b.under = func(n int) ([]broker.Quote, error) {
		if n == 0 {
			return spotAt(443.275, t0), nil
		}
		return nil, errors.New("snapshot failed")
	}
	r := newCore(b).Pull(context.Background(), []Target{target(1, 11, ClassAroundSpot, 95, Put), target(1, 12, ClassAroundSpot, 90, Put)})
	for _, id := range []int{11, 12} {
		row := rowOf(t, r, id)
		if row.UnderlyingPrice == nil || *row.UnderlyingPrice != 443.275 {
			t.Errorf("row %d underlying price %v, want 443.275", id, deref(row.UnderlyingPrice))
		}
		if row.UnderlyingEventTs == nil || !row.UnderlyingEventTs.Equal(t0) {
			t.Errorf("row %d event ts %v, want %v", id, row.UnderlyingEventTs, t0)
		}
		if row.Status != stOK {
			t.Errorf("row %d status %d, want ok (the pull goes on)", id, row.Status)
		}
	}
}

func deref(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}
