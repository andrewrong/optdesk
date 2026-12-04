package option_candidates_page

import (
	"reflect"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/pages/shared"

	"github.com/andrewrong/optdesk/internal/store"
)

func TestReasonsFromGates(t *testing.T) {
	t.Parallel()
	gates, err := shared.ParseGates(`[{"gate":"buy_price","status":"pass","reason":""},` +
		`{"gate":"events","status":"block","reason":"earnings_before_expiry"},` +
		`{"gate":"chain_fresh","status":"unknown","reason":"stale_chain"}]`)
	if err != nil {
		t.Fatal(err)
	}
	want := []reason{
		{"events", "block", "earnings_before_expiry", "Earnings date is before expiry"},
		{"chain_fresh", "unknown", "stale_chain", "Option chain is not from the latest trading day"},
	}
	if got := reasonsOf(gates); !reflect.DeepEqual(got, want) {
		t.Errorf("reasons = %+v", got)
	}
	// every code of option-candidates.md Decisions 7, 11 and 12 has a sentence
	for _, code := range []string{"no_buy_price", "earnings_before_expiry", "yield_below_cash", "stale_chain", "no_fx",
		"no_free_shares", "strike_floor", "early_assignment_risk"} {
		if s := reasonText(code); s == code || s == "" {
			t.Errorf("code %s has no sentence", code)
		}
	}
}

func TestEveryRuleCodeHasSentence(t *testing.T) {
	t.Parallel()
	// the 30 reason codes the gates and the page still use; above_buy_price stays for rows stored by an older run
	codes := []string{"no_buy_price", "above_buy_price",
		"no_quote", "no_bid", "no_ask", "small_bid_size", "wide_spread", "low_open_interest", "delayed_data",
		"earnings_before_expiry", "earnings_unsupported", "earnings_error", "no_earnings", "stale_earnings",
		"beyond_horizon", "stale_chain",
		"no_fit", "no_fx", "stale_account", "no_account",
		"yield_below_cash", "no_rate", "stale_rate",
		"no_free_shares",
		"below_floor", "no_floor",
		"early_assignment_risk", "no_dividend_info", "stale_dividend",
		"strike_floor"}
	if len(codes) != 30 {
		t.Fatalf("%d codes", len(codes))
	}
	for _, code := range codes {
		s := reasonText(code)
		if s == "" || s == code {
			t.Errorf("code %s has no sentence", code)
		}
		if strings.Contains(s, code) {
			t.Errorf("sentence of %s contains the code: %q", code, s)
		}
	}
}

func TestUnknownCodeShownAsCode(t *testing.T) {
	t.Parallel()
	gates, err := shared.ParseGates(`[{"gate":"new_gate","status":"block","reason":"brand_new_code"}]`)
	if err != nil {
		t.Fatal(err)
	}
	rs := reasonsOf(gates)
	if len(rs) != 1 || rs[0].Text != "brand_new_code" || rs[0].Code != "brand_new_code" {
		t.Errorf("reasons = %+v", rs)
	}
}

func TestBadGatesJSONKeepsRow(t *testing.T) {
	t.Parallel()
	bad := cand("short_put", 7, "blocked")
	bad.Gates = "not json"
	badMarks := cand("short_put", 8, "blocked")
	badMarks.Marks = "{"
	g := buildGroup(groupSpecs[0], "2026-11-09", "2026-11-09", []store.Candidate{bad, badMarks}, nil, rateRead{}, evidenceSet{})
	if g.Other == nil || len(g.Other.Rows) != 2 {
		t.Fatalf("rows dropped: %+v", g.Other)
	}
	r := g.Other.Rows[0]
	if c, ok := r.Cells["reasons"].(gap); !ok || c.Reason != "unreadable" {
		t.Errorf("reasons cell = %+v", r.Cells["reasons"])
	}
	if len(r.Reasons) != 0 || r.Cells["company"].(valueCell).Text != "ACME" {
		t.Errorf("row = %+v", r)
	}
	for _, g := range []string{`[{"gate":"Bad","status":"block","reason":"x"}]`, `[{"gate":"a","status":"maybe","reason":"x"}]`,
		`[{"gate":"a","status":"block","reason":""}]`, "null"} {
		if _, err := shared.ParseGates(g); err == nil {
			t.Errorf("shared.ParseGates(%s) has no error", g)
		}
	}
}

func TestAboveBuyMarkCarriesItsSentence(t *testing.T) {
	t.Parallel()
	c := store.Candidate{Marks: `["above_buy_price"]`}
	cell, ok := marksCell(c).(valueCell)
	if !ok {
		t.Fatalf("cell = %#v", marksCell(c))
	}
	if want := []string{"above_buy_price · Strike is above the buy price"}; !reflect.DeepEqual(cell.Badges, want) {
		t.Errorf("badges = %v", cell.Badges)
	}
}
