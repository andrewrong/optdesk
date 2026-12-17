package option_boards

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/pages/glossary_page"
)

// pathWord is a page path such as /options/tracking, which is a link target and not wording.
var pathWord = regexp.MustCompile(`/[a-z_]+(/[a-z_]+)*`)

var englishWord = regexp.MustCompile(`[A-Za-z][A-Za-z0-9]*`)

// idKeys are the keys whose values are ids, codes or tickers, not display text.
var idKeys = map[string]bool{
	"schema": true, "run_id": true, "build_id": true, "scope": true, "source": true, "run_status": true,
	"symbol": true, "name": true, "kind": true, "key": true, "expiry": true, "shade": true, "tone": true,
	"day_tone": true, "status": true, "reason": true, "gate": true, "id": true, "right": true,
	"gap": true, "label": true, // label is a schema id (pattern ^[a-z0-9_]{1,32}$), shown by no page yet
	"data_day": true, "data_time": true, "generated_at": true,
}

// englishLeft returns the English words of text that the glossary does not allow, after the allowed terms are taken out.
func englishLeft(text string) []string {
	text = pathWord.ReplaceAllString(text, " ")
	terms := glossary_page.Terms()
	sort.Slice(terms, func(i, j int) bool { return len(terms[i].Term) > len(terms[j].Term) })
	for _, tm := range terms {
		if tm.KeepEnglish {
			text = strings.ReplaceAll(text, tm.Term, " ")
		}
	}
	return englishWord.FindAllString(text, -1)
}

func collectStrings(v any, key string, out map[string]bool) {
	switch x := v.(type) {
	case string:
		if !idKeys[key] {
			out[x] = true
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

// covers: A2
func TestWordingFollowsGlossary(t *testing.T) {
	t.Parallel()
	for name, key := range map[string]string{"with rows": "AAPL", "no card": "NOPE"} {
		_, b := buildStockPayload(t, stockCfg(stockDay, stockFixture(), key), stockDay)
		var doc any
		if err := json.Unmarshal(b, &doc); err != nil {
			t.Fatal(err)
		}
		texts := map[string]bool{}
		collectStrings(doc, "", texts)
		for s := range texts {
			if left := englishLeft(s); len(left) > 0 {
				t.Errorf("%s: %q has English words outside the glossary: %v", name, s, left)
			}
		}
	}
}
