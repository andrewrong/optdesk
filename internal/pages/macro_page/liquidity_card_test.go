package macro_page

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

func cardOf(t *testing.T, f CardFunc) map[string]any {
	t.Helper()
	c := viewsConfig(LiquidityViews{Flow: okFlow(), State: okState()})
	c.Card = f
	b, err := Build(t.Context(), fakeReader{}, c, "2026-11-13", fixedAt)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateV4(t, b); err != nil {
		t.Fatalf("schema: %v\n%s", err, b)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	card, _ := m["liquidity_card"].(map[string]any)
	return card
}

// covers: A2
func TestMacroLiquidityCard(t *testing.T) {
	t.Parallel()
	card := cardOf(t, func(context.Context, store.SeriesReader, contracts.Day) (LiquidityCard, error) {
		return LiquidityCard{StateWord: "\u6b63\u5e38", Headline: "\u94f6\u884c\u4f53\u7cfb\u8d44\u91d1\u5145\u88d5\u3002"}, nil
	})
	if card["state_word"] != "\u6b63\u5e38" || card["headline"] != "\u94f6\u884c\u4f53\u7cfb\u8d44\u91d1\u5145\u88d5\u3002" || card["href"] != "/liquidity" {
		t.Fatalf("liquidity_card = %v", card)
	}
}

func TestMacroLiquidityCardOmittedOnError(t *testing.T) {
	t.Parallel()
	if card := cardOf(t, func(context.Context, store.SeriesReader, contracts.Day) (LiquidityCard, error) {
		return LiquidityCard{}, errors.New("unreadable")
	}); card != nil {
		t.Fatalf("liquidity_card = %v, want none", card)
	}
	if card := cardOf(t, nil); card != nil {
		t.Fatalf("liquidity_card = %v, want none", card)
	}
}
