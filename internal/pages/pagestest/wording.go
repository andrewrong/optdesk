package pagestest

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
)

var (
	// pathWord is a page path such as /options/tracking, a link target and not wording.
	pathWord = regexp.MustCompile(`/[a-z_]+(/[a-z_]+)*`)
	// codeName is a stored code or setting name such as no_input or put_delta_max: a name, not wording.
	codeName = regexp.MustCompile(`[a-z]+:T[0-9]+:[0-9]+|[A-Za-z0-9]+(_[A-Za-z0-9]+)+|job\.toml`)
	// englishWord has two letters or more: a single letter is a symbol such as A, V or x.
	englishWord = regexp.MustCompile(`[A-Za-z][A-Za-z0-9]+`)
)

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
	"as_of": true, "group": true, "date": true, "time": true, "market": true, "view": true, "state": true,
}

// Term is the part of a glossary term that the wording check reads. The pages module cannot import the glossary
// page from here, so a test hands its terms over with TermsOf.
type Term struct {
	Term        string
	Full        string
	KeepEnglish bool
}

// TermsOf converts the glossary terms (any slice of structs with Term, Full and KeepEnglish fields) to Terms.
func TermsOf(v any) []Term {
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var out []Term
	if err := json.Unmarshal(b, &out); err != nil {
		return nil
	}
	return out
}

// EnglishLeft returns the English words of text that the glossary does not allow, after the allowed terms
// and the extra names (tickers, ids of the fixtures) are taken out.
func EnglishLeft(terms []Term, text string, names ...string) []string {
	text = pathWord.ReplaceAllString(text, " ")
	text = codeName.ReplaceAllString(text, " ")
	for _, n := range names {
		text = strings.ReplaceAll(text, n, " ")
	}
	terms = slices.Clone(terms)
	sort.Slice(terms, func(i, j int) bool { return len(terms[i].Term) > len(terms[j].Term) })
	for _, tm := range terms {
		if tm.KeepEnglish {
			text = strings.ReplaceAll(text, tm.Term, " ")
		}
	}
	return englishWord.FindAllString(text, -1)
}

// fullKeys are the keys of the hints: a hint may name a glossary term by its English full name.
var fullKeys = map[string]bool{"hint": true}

func collect(v any, key string, out map[string]string) {
	switch x := v.(type) {
	case string:
		if !idKeys[key] {
			out[x] = key
		}
	case []any:
		for _, e := range x {
			collect(e, key, out)
		}
	case map[string]any:
		for k, e := range x {
			collect(e, k, out)
		}
	}
}

// WordingProblems lists the display strings of the page JSON docs that carry English words outside the glossary.
func WordingProblems(terms []Term, docs map[string][]byte, names ...string) []string {
	var bad []string
	for label, b := range docs {
		var doc any
		if err := json.Unmarshal(b, &doc); err != nil {
			bad = append(bad, fmt.Sprintf("%s: %v", label, err))
			continue
		}
		texts := map[string]string{}
		collect(doc, "", texts)
		for s, key := range texts {
			if fullKeys[key] {
				s = stripFull(terms, s)
			}
			if left := EnglishLeft(terms, s, names...); len(left) > 0 {
				bad = append(bad, fmt.Sprintf("%s %s: %q has English words outside the glossary: %v", label, key, s, left))
			}
		}
	}
	sort.Strings(bad)
	return bad
}

// OwnTexts returns doc with every string that also occurs in one of the inputs blanked out: what is left is
// the text a composer wrote itself, not the text of the member pages it copied.
func OwnTexts(doc []byte, inputs ...[]byte) ([]byte, error) {
	seen := map[string]string{}
	for _, in := range inputs {
		var v any
		if err := json.Unmarshal(in, &v); err != nil {
			return nil, fmt.Errorf("parse input: %w", err)
		}
		collect(v, "", seen)
	}
	var v any
	if err := json.Unmarshal(doc, &v); err != nil {
		return nil, fmt.Errorf("parse doc: %w", err)
	}
	return json.Marshal(blank(v, seen))
}

func blank(v any, seen map[string]string) any {
	switch x := v.(type) {
	case string:
		if _, ok := seen[x]; ok {
			return ""
		}
		return x
	case []any:
		for i, e := range x {
			x[i] = blank(e, seen)
		}
	case map[string]any:
		for k, e := range x {
			x[k] = blank(e, seen)
		}
	}
	return v
}

// stripFull takes the English full names of the glossary terms out of text.
func stripFull(terms []Term, text string) string {
	terms = slices.Clone(terms)
	sort.Slice(terms, func(i, j int) bool { return len(terms[i].Full) > len(terms[j].Full) })
	low := strings.ToLower(text)
	for _, tm := range terms {
		full := strings.ToLower(tm.Full)
		if full == "" {
			continue
		}
		for {
			i := strings.Index(low, full)
			if i < 0 {
				break
			}
			text = text[:i] + " " + text[i+len(full):]
			low = low[:i] + " " + low[i+len(full):]
		}
	}
	return text
}
