package optioneod

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// aliasBroker lists the contract of strike "from" under the conId of strike "to", as a broker that returns one
// contract twice.
type aliasBroker struct {
	*fakeBroker
	from, to string
}

func (b *aliasBroker) ResolveContract(ctx context.Context, c broker.Contract) (broker.Resolved, error) {
	res, err := b.fakeBroker.ResolveContract(ctx, c)
	if c.Strike == b.from && res.Listed {
		alias := c
		alias.Strike = b.to
		res.Contract.ConID = conID(alias)
	}
	return res, err
}

func optionConIDs(b *fakeBroker) map[int64]int {
	b.mu.Lock()
	defer b.mu.Unlock()
	got := map[int64]int{}
	for _, s := range b.snaps {
		if s.kind == broker.KindSnapshot {
			continue
		}
		for _, c := range s.cs {
			got[c.ConID]++
		}
	}
	return got
}

func TestDuplicateConIDRequestedOnce(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		chunk int
	}{
		{"same chunk", 50},
		{"across chunks", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			base := newRig(t, "2026-11-06 17:00")
			want := base.run(testDay, testKey)
			if want.Err != nil || want.Returned == 0 {
				t.Fatalf("baseline %+v", want)
			}

			r := newRig(t, "2026-11-06 17:00")
			r.b.chains[0].Strikes = []string{"95", "100", "105"}
			r.job.b = &aliasBroker{fakeBroker: r.b, from: "105", to: "95"}
			r.job.m.Chunk = tc.chunk
			res := r.run(testDay, testKey)
			if res.Err != nil {
				t.Fatalf("run %+v", res)
			}
			ids := optionConIDs(r.b)
			for id, n := range ids {
				if n != 1 {
					t.Errorf("conId %d requested %d times", id, n)
				}
			}
			if res.Returned != len(ids) || len(r.w.all()) != len(ids) {
				t.Fatalf("returned %d, rows %d, unique %d", res.Returned, len(r.w.all()), len(ids))
			}
		})
	}
}

func TestDedupeKeepsOrderAndZeroConID(t *testing.T) {
	t.Parallel()
	r := newRig(t, "2026-11-06 17:00")
	in := []broker.Contract{{ConID: 2, Strike: "a"}, {ConID: 0, Strike: "b"}, {ConID: 1}, {ConID: 2, Strike: "c"}, {ConID: 0, Strike: "d"}, {ConID: 1}}
	got := (&runState{j: r.job}).dedupe(underlying{Symbol: "TEST"}, in)
	want := []contracts.Day{"a", "b", "", "d"}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i, c := range got {
		if c.Strike != string(want[i]) {
			t.Fatalf("got %+v", got)
		}
	}
}
