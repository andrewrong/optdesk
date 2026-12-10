package home_companies_test

import (
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/home_companies"
)

// covers: A6
func TestHeldCompanyIvFromIbkr(t *testing.T) {
	t.Parallel()
	one := func(name, value string) []contracts.ReadingRecord {
		return []contracts.ReadingRecord{rec(name, "DEMOA", "2026-11-10", value, "ok")}
	}
	v := okView()
	// The own readings are still stored but must not be shown.
	v.rows[key{"market.iv30_own", "DEMOA"}] = one("market.iv30_own", "0.999")
	v.rows[key{"market.ivp_own", "DEMOA"}] = one("market.ivp_own", "0.888")
	v.rows[key{"market.iv_ibkr", "DEMOA"}] = one("market.iv_ibkr", "0.281000")
	v.rows[key{"market.ivr_ibkr", "DEMOA"}] = one("market.ivr_ibkr", "0.496016")
	v.rows[key{"market.ivp_ibkr", "DEMOA"}] = one("market.ivp_ibkr", "0.730159")
	m, _ := build(t, config(home_companies.Config{
		Rows: []home_companies.Row{{Market: "US", Symbol: "DEMOA"}},
		Read: v,
	}))
	vol := m["card"].(map[string]any)["rows"].([]any)[0].(map[string]any)["volatility"].(map[string]any)
	if got := vol["iv30"].(map[string]any)["text"]; got != "28.10% · IBKR series" {
		t.Errorf("iv30 text = %v, want 28.10%% · IBKR series", got)
	}
	if got := vol["ivp"].(map[string]any)["text"]; got != "73.02% · IBKR series" {
		t.Errorf("ivp text = %v, want 73.02%% · IBKR series", got)
	}
	label := vol["label"].(string)
	for _, want := range []string{"IBKR", "IV Rank 49.60%"} {
		if !strings.Contains(label, want) {
			t.Errorf("label = %q, want it to contain %q", label, want)
		}
	}
	if strings.Contains(label, "own ·") || strings.Contains(label, "iv30_v1") {
		t.Errorf("label = %q still names the own source", label)
	}
}
