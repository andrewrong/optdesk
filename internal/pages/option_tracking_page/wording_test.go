package option_tracking_page

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/trackapi"

	"github.com/andrewrong/optdesk/internal/pages/glossary_page"
)

// pathWord is a page path such as /options/tracking, which is a link target and not wording.
var pathWord = regexp.MustCompile(`/[a-z_]+(/[a-z_]+)*`)

// codeName is a stored code or setting name such as no_input, NO_QUOTE or put_delta_max, and the file job.toml: a name, not wording.
var codeName = regexp.MustCompile(`[A-Za-z0-9]+(_[A-Za-z0-9]+)+|job\.toml`)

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
	"outcome": true, "alias": true, "account": true,
	"icon": true, "align": true, "run_state": true, "run_day": true, "default_tab": true, "limit": true,
}

// fixtureTickers are tickers, currency codes, account aliases, ids and a broker field name of the fixtures: names, not wording.
var fixtureTickers = []string{"AAA", "BBB", "CCC", "DDD", "EEE", "AAPL", "MSFT", "USD", "JPY", "fifoPnlRealized", "main", "second", "T7", "T8", "T9", "s4"}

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
	pages := []Config{
		cfgFor(map[string]trackapi.TrackResult{"main": okResult()}, "main"),
		cfgFor(map[string]trackapi.TrackResult{"main": {Recent: []opt{sampleClosed("p0")}}}, "main"),
		cfgFor(map[string]trackapi.TrackResult{"main": {}}, "main"),
		cfgFor(nil),
	}
	for _, c := range pages {
		var doc any
		if err := json.Unmarshal(buildRaw(t, c), &doc); err != nil {
			t.Fatal(err)
		}
		collectStrings(doc, "", texts)
	}
	for _, m := range []map[string]string{codeTexts, reasonTexts, checkNotes, badgeMoneyness, badgeGuard} {
		for _, s := range m {
			texts[s] = "table"
		}
	}
	for s, key := range texts {
		if left := englishLeft(s); len(left) > 0 {
			t.Errorf("%s: %q has English words outside the glossary: %v", key, s, left)
		}
	}
}
