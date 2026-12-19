package option_boards

import (
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/store"
)

func TestLiveRefreshReasonsAreChinese(t *testing.T) {
	t.Parallel()
	// covers: A3
	cases := []struct{ reason, want string }{
		{"no_live_quote", "没有取到该合约的实时价"},
		{"no_live_spot", "没有取到正股实时价"},
		{"refresh_failed", "本次刷新失败"},
	}
	for _, tc := range cases {
		t.Run(tc.reason, func(t *testing.T) {
			t.Parallel()
			gates := `[{"gate":"quote","status":"block","reason":"` + tc.reason + `"}]`
			rows := []store.Candidate{stockRowOf(103, issuerApple, "2026-11-13", 3, "60", "blocked", nil, nil, gates)}
			p, _ := buildStockPayload(t, stockCfg(stockDay, rows, "AAPL"), stockDay)
			adv := cardOf(t, p, "c103").Advice
			if !strings.Contains(adv, tc.want) || strings.Contains(adv, tc.reason) || strings.Contains(adv, "建议：卖出") {
				t.Errorf("advice = %q, want %q and no raw reason", adv, tc.want)
			}
		})
	}
}
