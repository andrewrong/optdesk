// Package glossary_page builds the page.glossary_page.v1 view model: the glossary of the terms and abbreviations
// that optdesk pages show, grouped by category, with the Chinese name, the full name, the meaning and how optdesk
// uses each. The terms are read-only data; Terms and Allowed give them to the wording tests of other pages.
package glossary_page

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/pelletier/go-toml/v2"
)

// Term is one entry of the glossary.
type Term struct {
	Term        string // how the page writes it
	Zh          string // Chinese name
	Full        string // English full name
	Category    string
	Meaning     string
	Usage       string // where and by which rule optdesk uses it
	KeepEnglish bool   // the page keeps the English abbreviation
}

// Input is everything Build reads.
type Input struct {
	RunID string
	Now   time.Time // built_at; the page reads no clock
}

//go:embed terms.toml
var termsFile []byte

type termsDoc struct {
	Term []struct {
		Term        string `toml:"term"`
		Zh          string `toml:"zh"`
		Full        string `toml:"full"`
		Category    string `toml:"category"`
		Meaning     string `toml:"meaning"`
		Usage       string `toml:"usage"`
		KeepEnglish bool   `toml:"keep_english"`
	} `toml:"term"`
}

var load = sync.OnceValues(func() ([]Term, error) {
	var d termsDoc
	if err := toml.Unmarshal(termsFile, &d); err != nil {
		return nil, fmt.Errorf("parse terms.toml: %w", err)
	}
	out := make([]Term, len(d.Term))
	for i, t := range d.Term {
		out[i] = Term(t)
	}
	return out, nil
})

// Terms is a copy of the glossary entries, in file order. A broken file gives none; Build reports it.
func Terms() []Term {
	ts, _ := load()
	return slices.Clone(ts)
}

// Allowed reports whether word is a glossary term that pages may write in English.
func Allowed(word string) bool {
	for _, t := range Terms() {
		if t.KeepEnglish && t.Term == word {
			return true
		}
	}
	return false
}

type termJSON struct {
	Term        string `json:"term"`
	Zh          string `json:"zh"`
	Full        string `json:"full"`
	Meaning     string `json:"meaning"`
	Usage       string `json:"usage"`
	KeepEnglish bool   `json:"keep_english"`
}

type groupJSON struct {
	Category string     `json:"category"`
	Terms    []termJSON `json:"terms"`
}

type pageJSON struct {
	Schema        string      `json:"schema"`
	SchemaVersion int         `json:"schema_version"`
	RunID         string      `json:"run_id"`
	BuiltAt       string      `json:"built_at"`
	Title         string      `json:"title"`
	Rules         []string    `json:"rules"`
	Groups        []groupJSON `json:"groups"`
}

// Build is the JSON of page.glossary_page.v1: the terms grouped by category in the fixed order.
func Build(in Input) ([]byte, error) {
	ts, err := load()
	if err != nil {
		return nil, err
	}
	groups := make([]groupJSON, 0, len(categoryOrder))
	for _, c := range categoryOrder {
		g := groupJSON{Category: c, Terms: []termJSON{}}
		for _, t := range ts {
			if t.Category == c {
				g.Terms = append(g.Terms, termJSON{t.Term, t.Zh, t.Full, t.Meaning, t.Usage, t.KeepEnglish})
			}
		}
		groups = append(groups, g)
	}
	return json.Marshal(pageJSON{Schema: "glossary_page", SchemaVersion: 1, RunID: in.RunID,
		BuiltAt: in.Now.Format(time.RFC3339), Title: pageTitle, Rules: rules, Groups: groups})
}

var (
	categoryOrder = []string{catOption, catQuote, catRates, catCredit, catLiquidity, catAccount}
	rules         = []string{ruleKeepEnglish, ruleOtherZh, ruleNoBilingual}
)
