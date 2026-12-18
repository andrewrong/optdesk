package glossary_page

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

var categories = []string{"期权", "报价与流动性", "宏观利率", "信用与金融条件", "流动性与准备金", "账户与资金"}

type termDoc struct {
	Term        string `json:"term"`
	Zh          string `json:"zh"`
	Full        string `json:"full"`
	Meaning     string `json:"meaning"`
	Usage       string `json:"usage"`
	KeepEnglish bool   `json:"keep_english"`
}

type pageDoc struct {
	Schema        string   `json:"schema"`
	SchemaVersion int      `json:"schema_version"`
	Title         string   `json:"title"`
	Rules         []string `json:"rules"`
	Groups        []struct {
		Category string    `json:"category"`
		Terms    []termDoc `json:"terms"`
	} `json:"groups"`
}

func build(t *testing.T) pageDoc {
	t.Helper()
	b, err := Build(Input{RunID: "t", Now: time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	var d pageDoc
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	return d
}

// covers: A1
func TestGlossaryPageGroups(t *testing.T) {
	t.Parallel()
	d := build(t)
	if d.Schema != "glossary_page" || d.SchemaVersion != 1 || d.Title != "术语表" {
		t.Fatalf("head = %q %d %q", d.Schema, d.SchemaVersion, d.Title)
	}
	if len(d.Rules) == 0 {
		t.Fatal("no wording rule at the top")
	}
	if len(d.Groups) != len(categories) {
		t.Fatalf("groups = %d, want %d", len(d.Groups), len(categories))
	}
	var put *termDoc
	for i, g := range d.Groups {
		if g.Category != categories[i] || len(g.Terms) == 0 {
			t.Fatalf("group %d = %q with %d terms", i, g.Category, len(g.Terms))
		}
		for j := range g.Terms {
			if g.Terms[j].Term == "put" {
				put = &g.Terms[j]
			}
		}
	}
	if put == nil || put.Zh == "" || put.Full == "" || put.Meaning == "" || put.Usage == "" || !put.KeepEnglish {
		t.Fatalf("put entry = %+v", put)
	}
}

// covers: A2
func TestGlossaryCoversMacroTerms(t *testing.T) {
	t.Parallel()
	want := []string{"EFFR", "SOFR", "IORB", "3 个月美债收益率", "2 年美债收益率", "10 年美债收益率", "2s10s", "10y-3m",
		"breakeven", "HY OAS", "IG OAS", "Baa-10y", "NFCI", "STLFSI4", "DXY", "USD/JPY", "日本 10 年国债收益率",
		"准备金", "贴现窗口", "净流动性", "TGA", "RRP", "VIX", "VXN", "RVX", "MOVE", "FOMC", "CPI", "PCE", "PPI", "NFP", "JOLTS"}
	have := map[string]bool{}
	for _, x := range Terms() {
		have[x.Term] = true
	}
	for _, w := range want {
		if !have[w] {
			t.Errorf("term %q missing", w)
		}
	}
}

// covers: A3
func TestGlossaryEntriesComplete(t *testing.T) {
	t.Parallel()
	ts := Terms()
	if len(ts) < 60 {
		t.Fatalf("only %d terms", len(ts))
	}
	known := map[string]bool{}
	for _, c := range categories {
		known[c] = true
	}
	seen := map[string]bool{}
	for _, x := range ts {
		if strings.TrimSpace(x.Term) == "" || strings.TrimSpace(x.Zh) == "" || strings.TrimSpace(x.Meaning) == "" ||
			strings.TrimSpace(x.Usage) == "" || strings.TrimSpace(x.Full) == "" {
			t.Errorf("incomplete entry %+v", x)
		}
		if !known[x.Category] {
			t.Errorf("%q: unknown category %q", x.Term, x.Category)
		}
		if seen[x.Term] {
			t.Errorf("duplicate term %q", x.Term)
		}
		seen[x.Term] = true
	}
}

// covers: A1
func TestAllowedKeepsEnglishTermsOnly(t *testing.T) {
	t.Parallel()
	for _, w := range []string{"put", "Delta", "IV", "VIX", "SOFR", "HY OAS", "2s10s"} {
		if !Allowed(w) {
			t.Errorf("%q should be allowed in English", w)
		}
	}
	for _, w := range []string{"strike price", "行权价", "nonsense"} {
		if Allowed(w) {
			t.Errorf("%q should not be allowed", w)
		}
	}
}

// covers: A6
func TestUsageCarriesCodeThresholds(t *testing.T) {
	t.Parallel()
	usage := map[string]string{}
	for _, x := range Terms() {
		usage[x.Term] = x.Usage
	}
	for term, parts := range map[string][]string{
		"put":     {"0.15", "0.30"},
		"DTE":     {"21", "45"},
		"OI":      {"10"},
		"mid":     {"10%"},
		"Cushion": {"15%", "5%"},
	} {
		for _, p := range parts {
			if !strings.Contains(usage[term], p) {
				t.Errorf("usage of %q lacks %q: %q", term, p, usage[term])
			}
		}
	}
}

// covers: A1
func TestSpreadUsageThreeTiers(t *testing.T) {
	t.Parallel()
	var usage string
	for _, x := range Terms() {
		if x.Term == "买卖价差" {
			usage = x.Usage
		}
	}
	for _, p := range []string{"10%", "30%", "$0.10", "wide_spread_limit", "wide_spread", "价差宽·需挂单"} {
		if !strings.Contains(usage, p) {
			t.Errorf("usage lacks %q: %q", p, usage)
		}
	}
}
