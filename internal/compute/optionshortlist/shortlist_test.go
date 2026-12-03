package optionshortlist

import (
	"reflect"
	"strconv"
	"strings"
	"testing"

	api "github.com/andrewrong/optdesk/internal/compute/optionshortlistapi"
)

// out is a row the candidates job marked outside the strategy, with the reason mark it stores.
func out(key, reason string) api.Row {
	r := good(key)
	r.Marks = []string{"not_in_strategy", reason}
	return r
}

// good is a row that passes every check; tests change one field.
func good(key string) api.Row {
	return api.Row{
		Key: key, Company: "AAA", Ticker: "AAA", Strike: "645", Spot: "686.97",
		Delta: "-0.22", Bid: "5.10", Annualized: "0.20", DTE: "30",
	}
}

func sel(t *testing.T, rows ...api.Row) api.Result {
	t.Helper()
	r, err := New().Select(api.Input{Rows: rows})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func dropN(r api.Result, code string) int {
	for _, d := range r.Dropped {
		if d.Code == code {
			return d.N
		}
	}
	return 0
}

func TestDistanceFromStrikeAndSpot(t *testing.T) {
	t.Parallel()
	r := sel(t, good("a"))
	if r.Shown != 1 || !strings.HasPrefix(r.Groups[0].Rows[0].OTM, "6.1") {
		t.Fatalf("got %+v", r)
	}
	// the distance is shown, never judged here: a strike 3 percent out without marks stays
	low := good("b")
	low.Strike, low.Spot = "97", "100"
	if r = sel(t, low); r.Shown != 1 {
		t.Fatalf("got %+v", r)
	}
	r = sel(t, out("c", "otm_low:3:5-15"), out("d", "otm_high:20:5-15"))
	if r.Shown != 0 || dropN(r, "otm_low") != 1 || dropN(r, "otm_high") != 1 {
		t.Fatalf("got %+v", r)
	}
	if r.Bounds.OTMMinPct != "5" || r.Bounds.OTMMaxPct != "15" {
		t.Fatalf("bounds %+v", r.Bounds)
	}
}

func TestAnnualizedIsStoredYield(t *testing.T) {
	t.Parallel()
	a, b := good("a"), good("b")
	a.Company, a.Ticker, a.Annualized = "AAA", "AAA", "0.10"
	b.Company, b.Ticker, b.Annualized = "BBB", "BBB", "0.30"
	b.Bid = "0.01" // the bid over the strike would say otherwise; the stored text rules
	r := sel(t, a, b)
	if len(r.Groups) != 2 || r.Groups[0].Company != "BBB" || r.Groups[0].Best != "0.30" || r.Groups[1].Best != "0.10" {
		t.Fatalf("got %+v", r.Groups)
	}
}

func TestDeltaBoundFollowsStoredMarks(t *testing.T) {
	t.Parallel()
	b := out("b", "delta_out:0.35:0.15-0.25") // the owner set put_delta_max 0.25
	b.Delta = "-0.35"
	r := sel(t, good("a"), b)
	if r.Shown != 1 || r.Groups[0].Rows[0].AbsDelta != "0.22" || dropN(r, "delta_out") != 1 {
		t.Fatalf("got %+v", r)
	}
	if r.Bounds.DeltaMin != "0.15" || r.Bounds.DeltaMax != "0.25" {
		t.Fatalf("bounds %+v", r.Bounds)
	}
	// a row with no marks is shown whatever its delta: the rule judges nothing itself
	c := good("c")
	c.Delta = "-0.9"
	if r := sel(t, c); r.Shown != 1 {
		t.Fatalf("got %+v", r)
	}
}

func TestNoDeltaIsStoredReason(t *testing.T) {
	t.Parallel()
	a := out("a", "no_delta")
	a.Delta = ""
	if r := sel(t, a); dropN(r, "no_delta") != 1 || r.Shown != 0 {
		t.Fatalf("got %+v", r)
	}
}

func TestWideSpreadWithLowOpenInterestMarkDropped(t *testing.T) {
	t.Parallel()
	a := good("a")
	a.QuoteReason = "wide_spread"
	a.Marks = []string{"no_open_interest"}
	if r := sel(t, a); dropN(r, "no_open_interest") != 1 || r.Shown != 0 {
		t.Fatalf("got %+v", r)
	}
	b := good("b")
	b.QuoteReason = "low_open_interest"
	if r := sel(t, b); dropN(r, "no_open_interest") != 1 {
		t.Fatalf("got %+v", r)
	}
}

func TestWideSpreadAloneKeptWithBadge(t *testing.T) {
	t.Parallel()
	a := good("a")
	a.QuoteReason = "wide_spread"
	r := sel(t, a)
	if r.Shown != 1 || r.Groups[0].Rows[0].Liquidity != "wide_spread" {
		t.Fatalf("got %+v", r)
	}
}

func TestDropOrderIsFixed(t *testing.T) {
	t.Parallel()
	a := good("a")
	a.Bid = ""
	a.Delta = "-0.9"
	r := sel(t, a)
	want := []api.Drop{{Code: "no_bid", N: 1}}
	if !reflect.DeepEqual(r.Dropped, want) {
		t.Fatalf("got %+v", r.Dropped)
	}
	for _, q := range []string{"no_quote", "no_bid", "no_ask", "small_bid_size"} {
		b := good("b")
		b.QuoteReason = q
		if dropN(sel(t, b), "no_bid") != 1 {
			t.Fatalf("quote %s", q)
		}
	}
}

func TestCapKeepsBestYield(t *testing.T) {
	t.Parallel()
	var rows []api.Row
	for i, y := range []string{"0.11", "0.15", "0.12", "0.14", "0.13"} {
		r := good("k" + strconv.Itoa(i))
		r.Annualized = y
		if y == "0.11" || y == "0.12" { // the job kept the best three and marked the others
			r.Marks = []string{"not_in_strategy", "over_cap:3"}
		}
		rows = append(rows, r)
	}
	r := sel(t, rows...)
	if r.Shown != 3 || dropN(r, "over_cap") != 2 || r.Bounds.PerUnderlying != 3 {
		t.Fatalf("got %+v", r)
	}
	var keys []string
	for _, p := range r.Groups[0].Rows {
		keys = append(keys, p.Key)
	}
	if !reflect.DeepEqual(keys, []string{"k1", "k3", "k4"}) {
		t.Fatalf("keys %v", keys)
	}
}

func TestTieBreakStable(t *testing.T) {
	t.Parallel()
	a, b, c := good("a"), good("b"), good("c")
	b.Strike, c.Company, c.Ticker = "650", "CCC", "CCC"
	r1 := sel(t, a, b, c)
	r2 := sel(t, c, b, a)
	if !reflect.DeepEqual(r1, r2) {
		t.Fatalf("%+v vs %+v", r1, r2)
	}
	if r1.Groups[0].Company != "AAA" || r1.Groups[0].Rows[0].Key != "a" {
		t.Fatalf("got %+v", r1.Groups)
	}
}

func TestCountsAddUp(t *testing.T) {
	t.Parallel()
	rows := []api.Row{good("a"), good("b"), good("c"), good("d"), out("e", "delta_out:0.5:0.15-0.3")}
	rows[1].Bid = "0"
	rows[2].Spot = ""
	rows[3].Marks = []string{"unreadable_gates"}
	r := sel(t, append(rows, good("f"), good("g"))...)
	sum := r.Shown
	for _, d := range r.Dropped {
		sum += d.N
	}
	if r.Scanned != 7 || sum != r.Scanned || r.Shown != 3 {
		t.Fatalf("got %+v", r)
	}
	if r.DTEMin != "30" || r.DTEMax != "30" {
		t.Fatalf("got %+v", r)
	}
	st := good("s")
	st.EventsReason = "stale_chain"
	if sel(t, st).StaleChain != 1 {
		t.Fatal("stale")
	}
}

func TestUnreadableBidDropsRow(t *testing.T) {
	t.Parallel()
	a, b, c := good("a"), good("b"), good("c")
	b.Bid = "abc"
	c.Company, c.Ticker, c.Delta = "CCC", "CCC", "n/a"
	c.Marks = []string{"not_in_strategy", "no_delta"}
	r := sel(t, a, b, c)
	if r.Shown != 1 || dropN(r, "bad_row") != 1 || dropN(r, "no_delta") != 1 {
		t.Fatalf("got %+v", r)
	}
}
