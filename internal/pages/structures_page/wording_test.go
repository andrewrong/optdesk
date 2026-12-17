package structures_page_test

import (
	"encoding/json"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"context"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/pages/glossary_page"
	"github.com/andrewrong/optdesk/internal/pages/structures_page"
)

// pathWord is a page path such as /options/tracking, which is a link target and not wording.
var pathWord = regexp.MustCompile(`/[a-z_]+(/[a-z_]+)*`)

// codeName is a stored code or setting name such as no_input, NO_QUOTE or put_delta_max, and the file job.toml: a name, not wording.
var codeName = regexp.MustCompile(`[a-z]+:T[0-9]+:[0-9]+|[A-Za-z0-9]+(_[A-Za-z0-9]+)+|job\.toml`)

// englishWord has two letters or more: a single letter is a symbol such as A, V or x.
var englishWord = regexp.MustCompile(`[A-Za-z][A-Za-z0-9]+`)

// idKeys are the keys whose values are ids, codes, tickers, dates or times, not display text.
var idKeys = map[string]bool{
	"schema": true, "run_id": true, "build_id": true, "scope": true, "source": true, "run_status": true,
	"kind": true, "key": true, "id": true, "company": true, "ticker": true, "symbol": true, "tone": true,
	"status": true, "reason": true, "reasons": true, "code": true, "gate": true, "gap": true, "data_day": true,
	"data_time": true, "generated_at": true, "computed_at": true, "rule_version": true, "chain_day": true,
	"day": true, "expiry": true, "tier": true, "glyph_id": true, "currency": true, "right": true,
	"marks": true, "fit": true, "label_ids": true, "row_ids": true, "stock_url": true, "all_url": true, "buy_link": true,
	"outcome": true, "href": true, "stale_after": true, "unit": true, "pnl_unit": true, "price_unit": true, "severity": true, "alias": true, "account": true,
	"icon": true, "align": true, "run_state": true, "run_day": true, "default_tab": true, "limit": true,
}

// fixtureTickers are tickers, currency codes, account aliases, ids and a broker field name of the fixtures: names, not wording.
var fixtureTickers = []string{
	"MSFT",
	"NVDA",
	"TSLA",
	"P00200000",
	"ZZZ",
	"BETA",
	"AAA",
	"BBB",
	"CCC",
	"DDD",
	"EEE",
	"AAPL",
	"MSFT",
	"NVDA",
	"TSLA",
	"P00200000",
	"USD",
	"JPY",
	"fifoPnlRealized",
	"main",
	"second",
	"T7",
	"T8",
	"T9",
	"s0",
	"s1",
	"s2",
	"s3",
	"s4",
	"nq",
}

// englishLeft returns the English words of text that the glossary does not allow, after the allowed terms are taken out.
func englishLeft(text string) []string {
	text = pathWord.ReplaceAllString(text, " ")
	text = codeName.ReplaceAllString(text, " ")
	for _, tk := range fixtureTickers {
		text = strings.ReplaceAll(text, tk, " ")
	}
	terms := glossary_page.Terms()
	sort.Slice(terms, func(i, j int) bool { return len(terms[i].Term) > len(terms[j].Term) })
	for _, tm := range terms {
		if tm.KeepEnglish {
			text = strings.ReplaceAll(text, tm.Term, " ")
		}
	}
	return englishWord.FindAllString(text, -1)
}

func collectStrings(v any, key string, out map[string]string) {
	switch x := v.(type) {
	case string:
		if !idKeys[key] {
			out[x] = key
		}
	case []any:
		for _, e := range x {
			collectStrings(e, key, out)
		}
	case map[string]any:
		for k, e := range x {
			collectStrings(e, k, out)
		}
	}
}

// covers: A1
func TestWordingFollowsGlossary(t *testing.T) {
	t.Parallel()
	texts := map[string]string{}
	add := func(b []byte) {
		var doc any
		if err := json.Unmarshal(b, &doc); err != nil {
			t.Fatal(err)
		}
		collectStrings(doc, "", texts)
	}
	for _, name := range []string{"detail_spread", "detail_gaps"} {
		fx := readFixture(t, name)
		for _, id := range []string{spreadID, gapsID} {
			for _, quotes := range []bool{true, false} {
				b, err := structures_page.NewDetailPage(fx.config(quotes), "main", id).Build(context.Background(), nil, testDay, testAt)
				if err != nil {
					t.Fatal(err)
				}
				add(b)
			}
		}
	}
	for _, name := range []string{"list_ok", "list_gaps"} {
		raw, err := os.ReadFile("testdata/" + name + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var res compute.StructureResult
		if err := json.Unmarshal(raw, &res); err != nil {
			t.Fatal(err)
		}
		c := fixture{Result: res}.config(false)
		b, err := structures_page.NewListPage(c, "main").Build(context.Background(), nil, testDay, testAt)
		if err != nil {
			t.Fatal(err)
		}
		add(b)
	}
	golden, err := os.ReadFile("testdata/spreads.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	add(golden)
	for s, key := range texts {
		if left := englishLeft(s); len(left) > 0 {
			t.Errorf("%s: %q has English words outside the glossary: %v", key, s, left)
		}
	}
}
