package option_boards

import (
	"fmt"
	"slices"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/shared"
)

// The schema limit of the cards.
const maxStockCards = 10

// buildCards is one card per ok or blocked row, at most maxStockCards: the out-of-the-money puts in the stored order,
// then the in-the-money ones.
func buildCards(rows []stockRow, day contracts.Day, chosen int, cells []matrixCell, yen yenView) ([]chosenCard, error) {
	inMatrix := map[string]bool{}
	for _, c := range cells {
		inMatrix[c.Key] = true
	}
	cards := []chosenCard{}
	order := make([]int, len(rows))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return itmRank(rows[a]) - itmRank(rows[b]) })
	for _, i := range order {
		r := rows[i]
		if !r.ok() && r.C.Status != "blocked" {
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
		bid, ask := c.BidEod, gapText
		if c.Ask != nil {
			ask = *c.Ask
		}
		if l := r.Live; l != nil {
			bid, ask = l.Bid, l.Ask
		}
		key := cellKey(c.InstrumentID)
		amounts := []string{fmt.Sprintf(zhX17, c.Strike, c.Multiplier), zhX18 + c.BreakEven}
		if yen.on {
			amounts = []string{
				fmt.Sprintf(zhX17, yen.money(c.Strike), c.Multiplier),
				zhX19 + yen.money(times(c.Strike, c.Multiplier)),
				zhX20 + yen.money(times(c.BidEod, c.Multiplier)),
				zhX18 + yen.money(c.BreakEven),
			}
		}
		cards = append(cards, chosenCard{
			Key: key, Expiry: string(c.Expiry), Strike: c.Strike, Chosen: i == chosen, InMatrix: inMatrix[key],
			Title: fmt.Sprintf("put %s %s", c.Strike, md), PassTag: r.ok(),
			YieldLine: fmt.Sprintf(zhX21, r.yieldText(), c.DTE),
			Ladder:    []pair{{Label: "bid · " + quoteWhen(r), Text: bid}, {Label: "mid", Text: midText(bid, ask)}, {Label: "ask", Text: ask}},
			Advice:    adviceOf(r),
			Amounts:   amounts,
			Risk:      fmt.Sprintf(zhX23, c.Strike),
			Liquidity: liquidityOf(r, day),
		})
	}
	return cards, nil
}

func itmRank(r stockRow) int {
	if r.ITM {
		return 1
	}
	return 0
}

// buildMaps is one price map per matrix expiry: the cached spot and the break-even and strike of its ok rows.
func buildMaps(rows []stockRow, expiries []matrixExpiry, spot *shared.CurrentPrice, live bool, yen yenView) ([]priceMap, error) {
	maps := make([]priceMap, 0, len(expiries))
	for _, e := range expiries {
		pm := priceMap{Expiry: e.Expiry, Heading: e.Text, Description: zhX25, Marks: []mapMark{}, Bands: []mapBand{}}
		if spot != nil {
			if _, ok := numberLiteral(spot.Price); ok {
				shown := spot.Price
				if yen.on {
					shown = yen.money(spot.Price)
				}
				text := zhX26 + shown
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
				mapMark{Kind: "breakeven", Price: c.BreakEven, Text: zhX18 + be},
				mapMark{Kind: "strike", Price: c.Strike, Text: zhX27 + strike})
		}
		maps = append(maps, pm)
	}
	return maps, nil
}
