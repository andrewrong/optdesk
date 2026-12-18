package macro_page

import (
	"context"
	"log/slog"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// liquidityHref is the address of the liquidity page the card links to.
const liquidityHref = "/liquidity"

// LiquidityCard is the text of the card: the tightness state word and the headline sentence of the liquidity page.
type LiquidityCard struct {
	StateWord string
	Headline  string
}

// CardFunc returns the card text for day, reading from r (the reader Build was given).
type CardFunc func(ctx context.Context, r store.SeriesReader, day contracts.Day) (LiquidityCard, error)

type liquidityCard struct {
	StateWord string `json:"state_word"`
	Headline  string `json:"headline"`
	Href      string `json:"href"`
}

// cardFor is the card of day, or nil when c has no Card or it failed: the card is an extra and never fails the page.
func cardFor(ctx context.Context, r store.SeriesReader, c Config, day contracts.Day) *liquidityCard {
	if c.Card == nil {
		return nil
	}
	card, err := c.Card(ctx, r, day)
	if err != nil || card.StateWord == "" || card.Headline == "" {
		if err != nil {
			slog.Warn("macro page liquidity card unavailable", "component", "macro_page", "error", err.Error())
		}
		return nil
	}
	return &liquidityCard{StateWord: card.StateWord, Headline: card.Headline, Href: liquidityHref}
}
