package option_boards

import (
	"fmt"

	"github.com/andrewrong/optdesk/internal/pages/shared"
)

// The schema limit of the cards.
const maxStockCards = 10

// buildCards is one card per ok row in the stored order, at most maxStockCards.
func buildCards(rows []stockRow, chosen int, cells []matrixCell, yen yenView) ([]chosenCard, error) {
	inMatrix := map[string]bool{}
	for _, c := range cells {
		inMatrix[c.Key] = true
	}
	cards := []chosenCard{}
	for i, r := range rows {
		if !r.ok() {
			continue
		}
		if len(cards) == maxStockCards {
			break
		}
		c := r.C
		md, err := monthDay(c.Expiry)
		if err != nil {
			return nil, err
		}
		yt, err := yieldText(c.AnnualizedYield)
		if err != nil {
			return nil, fmt.Errorf("option_boards: yield of instrument %d: %w", c.InstrumentID, err)
		}
		ask := gapText
		if c.Ask != nil {
			ask = *c.Ask
		}
		key := cellKey(c.InstrumentID)
		amounts := []string{fmt.Sprintf("Strike %s · Multiplier %d", c.Strike, c.Multiplier), "Breakeven " + c.BreakEven}
		if yen.on {
			amounts = []string{
				fmt.Sprintf("Strike %s · Multiplier %d", yen.money(c.Strike), c.Multiplier),
				"Strike × multiplier " + yen.money(times(c.Strike, c.Multiplier)),
				"Premium " + yen.money(times(c.BidEod, c.Multiplier)),
				"Breakeven " + yen.money(c.BreakEven),
			}
		}
		cards = append(cards, chosenCard{
			Key: key, Expiry: string(c.Expiry), Strike: c.Strike, Chosen: i == chosen, InMatrix: inMatrix[key],
			Title: fmt.Sprintf("put %s %s", c.Strike, md), PassTag: true,
			YieldLine: fmt.Sprintf("%s · %d days", yt, c.DTE),
			Ladder:    []pair{{Label: "Bid", Text: c.BidEod}, {Label: "Mid", Text: gapText}, {Label: "Ask", Text: ask}},
			Advice:    "Advice: sell 1 put contract (close bid est., sold next day)",
			Amounts:   amounts,
			Risk:      fmt.Sprintf("Risk: assigned if the stock is below %s", c.Strike),
			Liquidity: fmt.Sprintf("Liquidity: volume %s · open interest %s", r.Eod.Volume, r.Eod.OpenInterest),
		})
	}
	return cards, nil
}

// buildMaps is one price map per matrix expiry: the cached spot and the break-even and strike of its ok rows.
func buildMaps(rows []stockRow, expiries []matrixExpiry, spot *shared.CurrentPrice, live bool, yen yenView) ([]priceMap, error) {
	maps := make([]priceMap, 0, len(expiries))
	for _, e := range expiries {
		pm := priceMap{Expiry: e.Expiry, Heading: e.Text, Description: "Move range n/a (compute has none yet)", Marks: []mapMark{}, Bands: []mapBand{}}
		if spot != nil {
			if _, ok := numberLiteral(spot.Price); ok {
				shown := spot.Price
				if yen.on {
					shown = yen.money(spot.Price)
				}
				text := "Last price " + shown
				if live {
					text = ZhSpotLabel + shown
				}
				pm.Marks = append(pm.Marks, mapMark{Kind: "spot", Price: spot.Price, Text: text})
			}
		}
		for _, r := range rows {
			c := r.C
			if string(c.Expiry) != e.Expiry {
				continue
			}
			if !r.ok() {
				continue
			}
			be, strike := c.BreakEven, c.Strike
			if yen.on {
				be, strike = yen.money(be), yen.money(strike)
			}
			pm.Marks = append(pm.Marks,
				mapMark{Kind: "breakeven", Price: c.BreakEven, Text: "Breakeven " + be},
				mapMark{Kind: "strike", Price: c.Strike, Text: "Strike " + strike})
		}
		maps = append(maps, pm)
	}
	return maps, nil
}
