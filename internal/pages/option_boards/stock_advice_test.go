package option_boards

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// The current price of stockCfg is 68: strikes 70 and 68 are in the money, 65 and 60 are not.
func moneynessRows() []store.Candidate {
	return []store.Candidate{
		stockRowOf(111, issuerApple, "2026-11-13", 3, "70", "ok", new(1), new(1), gatesPass),
		stockRowOf(112, issuerApple, "2026-11-13", 3, "68", "ok", new(2), new(2), gatesPass),
		stockRowOf(113, issuerApple, "2026-11-13", 3, "65", "ok", new(3), new(3), gatesPass),
		stockRowOf(114, issuerApple, "2026-11-13", 3, "60", "ok", new(4), new(4), gatesPass),
	}
}

func TestStockCardITMNeverAdvised(t *testing.T) {
	t.Parallel()
	// covers: A1
	p, _ := buildStockPayload(t, stockCfg(stockDay, moneynessRows(), "AAPL"), stockDay)
	// 70 is above the price of 68, and 68 is equal to it: each advice says which.
	for key, advice := range map[string]string{"c111": "不建议卖出：行权价高于现价（价内）", "c112": "不建议卖出：行权价等于现价（价内）"} {
		c := cardOf(t, p, key)
		if c.Advice != advice {
			t.Errorf("%s advice = %q, want %q", key, c.Advice, advice)
		}
		if !strings.Contains(c.YieldLine, "价内，不计") || strings.Contains(c.YieldLine, "%") {
			t.Errorf("%s yield line = %q, want 价内，不计", key, c.YieldLine)
		}
		if c.Chosen {
			t.Errorf("%s is in the money and chosen", key)
		}
	}
	var order []string
	for _, c := range p.Cards {
		order = append(order, c.Key)
	}
	if want := []string{"c113", "c114", "c111", "c112"}; !slices.Equal(order, want) {
		t.Errorf("card order = %q, want %q", order, want)
	}
	if !cardOf(t, p, "c113").Chosen {
		t.Errorf("want the best out-of-the-money card c113 chosen")
	}
	for _, l := range p.Contracts.Rows {
		if (l.Cells[1] == "70" || l.Cells[1] == "68") && l.Cells[10] != "价内，不计" {
			t.Errorf("contract row %s yield = %q, want 价内，不计", l.Cells[1], l.Cells[10])
		}
	}
	for _, c := range p.Matrix.Cells {
		if (c.Key == "c111" || c.Key == "c112") && c.YieldText != "价内，不计" {
			t.Errorf("cell %s yield = %q, want 价内，不计", c.Key, c.YieldText)
		}
	}
}

func TestStockCardNoTierNoAdvice(t *testing.T) {
	t.Parallel()
	// covers: A3
	cfg := stockCfg(stockDay, moneynessRows(), "AAPL")
	cfg.Tiers = nil
	p, _ := buildStockPayload(t, cfg, stockDay)
	c := cardOf(t, p, "c113")
	if c.Advice != "没有判定，不给建议" {
		t.Errorf("advice = %q, want 没有判定，不给建议", c.Advice)
	}
}

func TestStockCardFitIsAdvised(t *testing.T) {
	t.Parallel()
	// covers: A2
	cfg := stockCfg(stockDay, moneynessRows(), "AAPL")
	cfg.Tiers = func(context.Context, contracts.Day) (map[int]ContractTier, error) {
		return map[int]ContractTier{
			111: {Tier: TierFits},
			113: {Tier: TierFits},
			114: {Tier: TierCheck, Reasons: []string{"价差宽", "Delta 超上限"}},
		}, nil
	}
	p, _ := buildStockPayload(t, cfg, stockDay)
	if got := cardOf(t, p, "c113").Advice; !strings.HasPrefix(got, "建议：卖出 1 张 put") {
		t.Errorf("fits advice = %q", got)
	}
	if got := cardOf(t, p, "c114").Advice; got != "待查：价差宽、Delta 超上限" {
		t.Errorf("check advice = %q", got)
	}
	if got := cardOf(t, p, "c111").Advice; strings.Contains(got, "建议：卖出") {
		t.Errorf("an in-the-money fits put is advised: %q", got)
	}
	cfg.Tiers = func(context.Context, contracts.Day) (map[int]ContractTier, error) {
		return map[int]ContractTier{113: {Tier: TierGrey, Reasons: []string{"没有 bid"}}}, nil
	}
	p, _ = buildStockPayload(t, cfg, stockDay)
	if got := cardOf(t, p, "c113").Advice; got != "不建议卖出：没有 bid" {
		t.Errorf("grey advice = %q", got)
	}
}
