package optioneod

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// idMapBroker answers ResolveContract with the con_id its map holds for "strike right"; absent keys keep the
// fakeBroker's own id.
type idMapBroker struct {
	*fakeBroker
	ids map[string]int64
}

func (b *idMapBroker) ResolveContract(ctx context.Context, c broker.Contract) (broker.Resolved, error) {
	r, err := b.fakeBroker.ResolveContract(ctx, c)
	if id, ok := b.ids[c.Strike+" "+c.Right]; ok && r.Listed {
		r.Contract.ConID = id
	}
	return r, err
}

func (b *idMapBroker) quoted() map[int64]int {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := map[int64]int{}
	for _, s := range b.snaps {
		if s.kind == broker.KindSnapshot {
			continue
		}
		for _, c := range s.cs {
			n[c.ConID]++
		}
	}
	return n
}

func TestRunRequestsEachConIDOnce(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		ids          map[string]int64
		wantReturned int
		wantAsked    map[int64]int
	}{
		{"no duplicate", nil, 4, map[int64]int{950: 1, 951: 1, 1000: 1, 1001: 1}},
		// A1: same chunk (95C and 95P share an id; chunk = 2).
		{"duplicate in one chunk", map[string]int64{"95 P": 950}, 3, map[int64]int{950: 1, 1000: 1, 1001: 1}},
		// A2: 95C and 100C share an id and fall in different chunks.
		{"duplicate across chunks", map[string]int64{"100 C": 950}, 3, map[int64]int{950: 1, 951: 1, 1001: 1}},
		// A4: con_id 0 is unknown, every such contract stays.
		{"zero con_id kept", map[string]int64{"95 P": 0, "100 C": 0}, 4, map[int64]int{0: 2, 950: 1, 1001: 1}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newRig(t, "2026-11-06 17:00")
			b := &idMapBroker{fakeBroker: r.b, ids: tc.ids}
			job, err := build([]byte(runToml), b, r.res, r.w, r.clk)
			if err != nil {
				t.Fatal(err)
			}
			res := job.Run(context.Background(), testDay, []contracts.ExpectedKey{testKey})
			if res.Err != nil || res.Returned != tc.wantReturned { // A3
				t.Fatalf("result %+v, want returned %d", res, tc.wantReturned)
			}
			got := b.quoted()
			if len(got) != len(tc.wantAsked) {
				t.Fatalf("asked %v, want %v", got, tc.wantAsked)
			}
			for id, n := range tc.wantAsked {
				if got[id] != n {
					t.Fatalf("asked %v, want %v", got, tc.wantAsked)
				}
			}
		})
	}
}
