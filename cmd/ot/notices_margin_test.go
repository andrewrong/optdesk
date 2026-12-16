package main

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/bar"
)

type fakeCloseIDs map[string]int64

func (f fakeCloseIDs) ID(_ context.Context, symbol string) (int64, bool, error) {
	id, ok := f[symbol]
	return id, ok, nil
}

type fakeBars struct {
	rows  map[int64][]contracts.PriceBar
	asked []string
}

func (f *fakeBars) PriceBars(_ context.Context, id int64, basis string, from, to contracts.Day) ([]contracts.PriceBar, error) {
	f.asked = append(f.asked, basis+" "+string(from)+" "+string(to))
	return f.rows[id], nil
}

var _ bar.PriceBarReader = (*fakeBars)(nil)

func dayBar(day, closePx string) contracts.PriceBar {
	d, _ := time.Parse("2006-01-02", day)
	return contracts.PriceBar{SessionDay: types.SerializableDate{Time: d}, Close: closePx}
}

func TestNoticesWireMarginUsageSources(t *testing.T) {
	t.Parallel()
	// covers: A7
	book := []string{"mine", "wife", "daughter"}
	cases := []struct {
		raw  string
		want map[string]string
	}{
		{"", map[string]string{"mine": "real", "wife": "cash", "daughter": "cash"}},
		{"mine=real,wife=estimate,daughter=cash", map[string]string{"mine": "real", "wife": "estimate", "daughter": "cash"}},
		{"wife=estimate, nobody=real, daughter=bogus", map[string]string{"mine": "real", "wife": "estimate", "daughter": "cash"}},
	}
	for _, c := range cases {
		if got := marginSources(c.raw, "mine", book); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q: got %v want %v", c.raw, got, c.want)
		}
	}
}

func TestNoticesWireMarginUsageCloses(t *testing.T) {
	t.Parallel()
	// covers: A7
	bars := &fakeBars{rows: map[int64][]contracts.PriceBar{
		1: {dayBar("2026-11-04", "10"), dayBar("2026-11-05", "11.5")},
		2: {},
	}}
	r := barCloses{ids: fakeCloseIDs{"AAA": 1, "BBB": 2}, bars: bars}
	got, err := r.Closes(t.Context(), []string{"AAA", "BBB", "CCC"}, "2026-11-05")
	if err != nil {
		t.Fatal(err)
	}
	if want := []compute.NoticeClose{{Symbol: "AAA", Price: "11.5"}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	if want := []string{"trades 2026-10-26 2026-11-05", "trades 2026-10-26 2026-11-05"}; !reflect.DeepEqual(bars.asked, want) {
		t.Fatalf("asked %v", bars.asked)
	}
}

func TestNoticesWireMarginUsagePage(t *testing.T) {
	t.Parallel()
	// covers: A7
	f := newNoticesFixture(t, noticesEnv(t))
	f.a.profile.Name = "real"
	prev := f.a.getenv
	f.a.getenv = func(k string) string {
		if k == marginSourcesEnv {
			return "b=estimate"
		}
		return prev(k)
	}
	rd := siteReaders{cands: demoCandidates{}, noticeAccount: demoNoticeAccount{}}
	if _, err := buildNotices(t.Context(), f.a, noticesClock, "2026-11-05", rd); err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"m": "real", "b": "estimate"}; !reflect.DeepEqual(f.margin.sources, want) {
		t.Fatalf("sources %v want %v", f.margin.sources, want)
	}
}
