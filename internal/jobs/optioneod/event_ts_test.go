package optioneod

import (
	"context"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
)

// tsBroker answers the underlying snapshot with the given quote fields and stamps the option quotes with optTs.
type tsBroker struct {
	*fakeBroker
	snap  broker.Quote
	optTs *time.Time
}

func (b *tsBroker) Snapshot(ctx context.Context, kind broker.Kind, cs []broker.Contract) ([]broker.Quote, error) {
	if kind == broker.KindSnapshot {
		q := b.snap
		q.Contract = cs[0]
		return []broker.Quote{q}, nil
	}
	qs, err := b.fakeBroker.Snapshot(ctx, kind, cs)
	for i := range qs {
		qs[i].EventTs = b.optTs
	}
	return qs, err
}

func tsAt(h, m int) *time.Time {
	t := time.Date(2026, 11, 6, h, m, 0, 0, time.UTC)
	return &t
}

// covers: A1
func TestEodWritesUnderlyingEventTsWithSnapshotPrice(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		snap broker.Quote
		want float64
	}{
		{"last", broker.Quote{Last: new(float64(101)), EventTs: tsAt(20, 59)}, 101},
		{"close", broker.Quote{Close: new(float64(102)), EventTs: tsAt(20, 59)}, 102},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newRig(t, "2026-11-06 17:00")
			r.job.b = &tsBroker{fakeBroker: r.b, snap: tc.snap, optTs: tsAt(21, 30)}
			if res := r.run(testDay, testKey); res.Err != nil || res.Returned != 4 {
				t.Fatalf("%+v", res)
			}
			for i, row := range r.w.all() {
				if row.UnderlyingPrice == nil || *row.UnderlyingPrice != tc.want {
					t.Fatalf("row %d price %v", i, row.UnderlyingPrice)
				}
				if row.UnderlyingEventTs == nil || !row.UnderlyingEventTs.Equal(*tc.snap.EventTs) || row.UnderlyingEventTs.Location() != time.UTC {
					t.Fatalf("row %d underlying_event_ts %v, want %v", i, row.UnderlyingEventTs, tc.snap.EventTs)
				}
			}
		})
	}
}

// covers: A2
func TestEodUnderlyingEventTsFallbackAndNull(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		snap      broker.Quote
		wantPrice float64
		wantTs    *time.Time
	}{
		// the snapshot has only UndPrice: the row keeps the option quote's own UndPrice (100) and that quote's time
		{"option quote UndPrice keeps its own time", broker.Quote{UndPrice: new(float64(103)), EventTs: tsAt(20, 59)}, 100, tsAt(21, 30)},
		// the price is a bid/ask mid: there is no time, the option quote's UndPrice still wins and has its time
		{"mid without option UndPrice has no time", broker.Quote{Bid: new(float64(98)), Ask: new(float64(102)), EventTs: tsAt(20, 59)}, 100, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newRig(t, "2026-11-06 17:00")
			r.b.noUndPrice = tc.wantTs == nil
			r.job.b = &tsBroker{fakeBroker: r.b, snap: tc.snap, optTs: tsAt(21, 30)}
			if res := r.run(testDay, testKey); res.Err != nil || res.Returned != 4 {
				t.Fatalf("%+v", res)
			}
			for i, row := range r.w.all() {
				if row.UnderlyingPrice == nil || *row.UnderlyingPrice != tc.wantPrice {
					t.Fatalf("row %d price %v, want %v", i, row.UnderlyingPrice, tc.wantPrice)
				}
				if tc.wantTs == nil && row.UnderlyingEventTs != nil {
					t.Fatalf("row %d underlying_event_ts %v, want nil", i, row.UnderlyingEventTs)
				}
				if tc.wantTs != nil && (row.UnderlyingEventTs == nil || !row.UnderlyingEventTs.Equal(*tc.wantTs)) {
					t.Fatalf("row %d underlying_event_ts %v, want %v", i, row.UnderlyingEventTs, tc.wantTs)
				}
			}
		})
	}
}
