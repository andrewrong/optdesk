package option_candidates_page

import (
	"slices"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/optionshortlistapi"
	"github.com/andrewrong/optdesk/internal/store"
)

// limitRows are a plain put (instrument 1) and a put of the limit tier (instrument 2): strike 85, 39 days,
// bid 2.00, ask 2.60, so spread 0.60 is 26.1% of mid 2.30.
func limitRows() []store.Candidate {
	plain := tierPut(1, "ok", "85.00", "0.42")
	wide := tierPut(2, "ok", "85.00", "2.00")
	wide.Ask = new("2.60")
	wide.Marks = `["wide_spread_limit","wide_spread_pct:26.1","wide_ann_bid:22.0","wide_ann_mid:25.3","wide_limit_price:2.15","open_interest:50"]`
	return []store.Candidate{plain, wide}
}

// covers: A5
func TestWideSpreadLimitTier(t *testing.T) {
	t.Parallel()
	rows := limitRows()
	c := shortConfig(rows, &fakeShortlister{res: optionshortlistapi.Result{Bounds: testBounds}}, true)
	v := buildTiersOf(t, c)
	tier := tierByID(v, "wide_spread_limit")
	if tier == nil {
		t.Fatalf("tiers %v", tierIDs(v))
	}
	if tier.Word != "价差宽·需挂单" || len(tier.Rows) != 1 || tier.Rows[0].ID != keyOf(rows, 1) {
		t.Fatalf("tier %q rows %+v", tier.Word, tier.Rows)
	}
	want := "价差 26.1%；按 bid 年化 22.0%，按 mid 年化 25.3%；建议从 mid 挂单，不低于 bid+¼价差 $2.15；未平仓量 50，建议 1–2 张"
	if got := tier.Rows[0].LimitHint; got == nil || *got != want {
		t.Errorf("hint %q, want %q", deref(got), want)
	}
	fits := tierByID(v, "fits")
	if fits == nil || len(fits.Rows) != 1 || fits.Rows[0].ID != keyOf(rows, 0) {
		t.Errorf("fits tier %+v", fits)
	}
}

// covers: A6
func TestShortListSkipsWideLimit(t *testing.T) {
	t.Parallel()
	rows := limitRows()
	s := &fakeShortlister{res: optionshortlistapi.Result{Bounds: testBounds}}
	listOf(t, shortConfig(rows, s, true))
	if s.calls() != 1 {
		t.Fatalf("calls %d", s.calls())
	}
	var keys []string
	for _, r := range s.in[0].Rows {
		keys = append(keys, r.Key)
	}
	if want := []string{keyOf(rows, 0)}; !slices.Equal(keys, want) {
		t.Errorf("shortlist input %v, want %v", keys, want)
	}
}
