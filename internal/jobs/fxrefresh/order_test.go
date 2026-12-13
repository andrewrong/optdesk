package fxrefresh

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/sourceorder"
)

// historySeeing is a history client that records whether the FRED source had been asked when IB was.
type historySeeing struct {
	*fakeHistory
	src          *fakeSource
	fredBeforeIB bool
}

func (h *historySeeing) Bars(ctx context.Context, q broker.BarQuery) ([]broker.Bar, error) {
	h.fredBeforeIB = len(h.src.plans) > 0
	return h.fakeHistory.Bars(ctx, q)
}

func orderJob(t *testing.T, toml string) (contracts.Job, *historySeeing, *fakeSource) {
	t.Helper()
	src := &fakeSource{pts: []contracts.SeriesPoint{fpt("2026-11-05", new(151.1))}}
	h := &historySeeing{fakeHistory: &fakeHistory{}, src: src}
	st := &memFx{}
	j, err := New(&fakeBroker{listed: true}, h, st, st, fixedClock{})
	if err != nil {
		t.Fatal(err)
	}
	if !AttachSecondary(j, src) {
		t.Fatal("attach refused")
	}
	c, err := sourceorder.Parse([]byte(toml), "test")
	if err != nil {
		t.Fatal(err)
	}
	if err := WithSourceOrder(j, c); err != nil {
		t.Fatal(err)
	}
	return j, h, src
}

// covers: A2
func TestFetchOrderFollowsSourceConfig(t *testing.T) {
	t.Parallel()
	t.Run("a source the order leaves out is not asked", func(t *testing.T) {
		t.Parallel()
		j, _, src := orderJob(t, "[fx_rate]\ndefault = [\"ibkr_midpoint\"]\n")
		if res := j.Run(context.Background(), runDay, usdjpy); res.Err != nil {
			t.Fatal(res.Err)
		}
		if len(src.plans) != 0 {
			t.Fatalf("fred asked: %+v", src.plans)
		}
	})
	t.Run("the listed order is the asking order", func(t *testing.T) {
		t.Parallel()
		j, h, src := orderJob(t, "[fx_rate]\ndefault = [\"fred_h10\", \"ibkr_midpoint\"]\n")
		if res := j.Run(context.Background(), runDay, usdjpy); res.Err != nil {
			t.Fatal(res.Err)
		}
		if len(src.plans) != 1 || len(h.queries) == 0 || !h.fredBeforeIB {
			t.Fatalf("fred plans %d, IB queries %d, fred before IB %v", len(src.plans), len(h.queries), h.fredBeforeIB)
		}
	})
	t.Run("an order without the midpoint is refused", func(t *testing.T) {
		t.Parallel()
		j, _, _ := orderJob(t, "")
		c, err := sourceorder.Parse([]byte("[fx_rate]\ndefault = [\"fred_h10\"]\n[rank]\nfx_rate = [\"fred_h10\"]\n"), "test")
		if err != nil {
			t.Fatal(err)
		}
		if err := WithSourceOrder(j, c); err == nil {
			t.Fatal("accepted")
		}
	})
}
