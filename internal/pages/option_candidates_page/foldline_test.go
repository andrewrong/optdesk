package option_candidates_page

import (
	"encoding/json"
	"maps"
	"strconv"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/optiontier"
	"github.com/andrewrong/optdesk/internal/compute/optiontierapi"
	"github.com/andrewrong/optdesk/internal/store"
)

// The page reads the fold reason of a row from its verdict and marks; the real judge gives only the counts per
// reason. Both must agree.
func TestFoldCodesAddUpToTheBlockCounts(t *testing.T) {
	t.Parallel()
	mods := []func(*optiontierapi.Row){
		func(*optiontierapi.Row) {},
		func(r *optiontierapi.Row) { r.Strike = "105" },
		func(r *optiontierapi.Row) { r.BuyPrice = "" },
		func(*optiontierapi.Row) {}, // a third shown row fills the cap, so the over_cap row stays folded
		func(r *optiontierapi.Row) { r.Bid = "" },
		func(r *optiontierapi.Row) { r.Marks = []string{"no_open_interest"} },
		func(r *optiontierapi.Row) { r.Marks = []string{"not_in_strategy", "otm_low:1:5-15"} },
		func(r *optiontierapi.Row) { r.Marks = []string{"not_in_strategy", "otm_high:20:5-15"} },
		func(r *optiontierapi.Row) { r.Marks = []string{"not_in_strategy", "no_delta"} },
		func(r *optiontierapi.Row) { r.Marks = []string{"not_in_strategy", "delta_out:0.45:0.15-0.3"} },
		func(r *optiontierapi.Row) {
			r.Marks = []string{"wide_spread_limit", "not_in_strategy", "over_cap:3"}
		},
	}
	in := optiontierapi.Input{Day: "2026-11-17", Params: bandParams}
	cands := map[string]store.Candidate{}
	for i, mod := range mods {
		r := optiontierapi.Row{
			Key: strconv.Itoa(i), Company: "7", ChainDay: "2026-11-17", Expiry: "2026-12-17", DTE: 30,
			Spot: "100", Strike: "90", Bid: "1", BuyPrice: "95", Delta: "-0.20", Multiplier: "100", IV: "0.3",
		}
		mod(&r)
		marks, err := json.Marshal(r.Marks)
		if err != nil {
			t.Fatal(err)
		}
		in.Rows = append(in.Rows, r)
		cands[r.Key] = store.Candidate{Marks: string(marks)}
	}
	res, err := optiontier.New(&fakeEval{}).Judge(in)
	if err != nil {
		t.Fatal(err)
	}
	verdicts := map[string]optiontierapi.Verdict{}
	for _, v := range res.Verdicts {
		verdicts[v.Key] = v
	}
	got, want := map[string]int{}, map[string]int{}
	for _, k := range res.Blocks[0].Folded {
		got[foldCodeOf(verdicts[k], cands[k])]++
	}
	for _, w := range res.Blocks[0].Why {
		want[w.Code] = w.N
	}
	if !maps.Equal(got, want) || len(want) < 8 {
		t.Errorf("row reasons %v, block counts %v", got, want)
	}
}
