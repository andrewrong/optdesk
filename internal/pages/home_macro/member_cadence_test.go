package home_macro_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// withInputDays is the day-05 reading whose inputs carry the given data days.
func withInputDays(t *testing.T, days map[string]string) contracts.ReadingRecord {
	t.Helper()
	r := row(t, day, "55", "steady")
	r.Parameters = nil
	params := []map[string]any{{"param": "band", "value_num": nil, "value_tag": "steady"}}
	for in, d := range days {
		params = append(params, map[string]any{"param": in + ".data_day", "value_num": nil, "value_tag": d})
	}
	raw, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &r.Parameters); err != nil {
		t.Fatal(err)
	}
	return r
}

// covers: A1
func TestMacroStaleByInputCadence(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		days       map[string]string
		staleAfter string
		names      string // input the stale text must name, "" for none
	}{
		// net_liquidity is the weekly input (WALCL); 4 days old it is inside its week, so the daily inputs rule.
		{"weekly input inside its cycle", map[string]string{"net_liquidity": "2026-11-01", "hy_oas": "2026-11-05", "us10y": "2026-11-05"},
			"2026-11-09T09:30:00+08:00", ""},
		// 16 days old it is past a weekly series' limit and named.
		{"weekly input past its cycle", map[string]string{"net_liquidity": "2026-10-20", "hy_oas": "2026-11-05"},
			"2026-10-31T09:30:00+08:00", "net_liquidity"},
		// a daily input 8 days old is past the daily limit and named.
		{"daily input past its limit", map[string]string{"net_liquidity": "2026-11-01", "hy_oas": "2026-10-28"},
			"2026-11-01T09:30:00+08:00", "hy_oas"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c, _ := easeCardOf(t, build(t, readerOf(withInputDays(t, tc.days))))
			if c.Card.Stale.StaleAfter != tc.staleAfter {
				t.Errorf("stale_after = %q, want %q", c.Card.Stale.StaleAfter, tc.staleAfter)
			}
			for in := range tc.days {
				if named := strings.Contains(c.Card.Stale.Text, in); named != (in == tc.names) {
					t.Errorf("text %q names %s = %v, want %v", c.Card.Stale.Text, in, named, in == tc.names)
				}
			}
		})
	}
}
