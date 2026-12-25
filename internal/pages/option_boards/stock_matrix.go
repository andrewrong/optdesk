package option_boards

import (
	"fmt"
	"sort"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// The schema limits of the matrix.
const (
	maxStrikes  = 100
	maxExpiries = 30
	maxCells    = 2000

	matrixLegend = zhX34
)

func cellKey(id int) string { return fmt.Sprintf("c%d", id) }

// expiryLabel is "11-13 Fri · 3 days" of a stored expiry and DTE.
func expiryLabel(expiry contracts.Day, dte int) (string, error) {
	md, err := monthDay(expiry)
	if err != nil {
		return "", err
	}
	wd, err := weekdayText(expiry)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(zhX35, md, wd, dte), nil
}

// deltaText is the delta text the gap word, the gap word for null.
func deltaText(d *string) string {
	if d == nil {
		return zhX36
	}
	return "Δ " + signedText(*d)
}

// yieldText is the yield of the row's card and cell: the one of the candidates page, none of an in-the-money put.
func (r stockRow) yieldText() string {
	switch y := r.yield(); y {
	case zhITMYield:
		return y
	case "":
		return zhX37
	default:
		return zhX38 + y
	}
}

// yield is the figure behind yieldText, "" when there is none.
func (r stockRow) yield() string {
	switch {
	case r.ITM:
		return zhITMYield
	case r.Tier == nil:
		return ""
	}
	return r.Tier.Yield
}

// hasBid is false for the empty stored bid and for the gap text: such a row has no premium and no yield.
func hasBid(bid string) bool { return bid != "" && bid != gapText }

// premiumText is the gap word, or the gap word for a missing bid.
func premiumText(bid string) string {
	if !hasBid(bid) {
		return zhX39
	}
	return zhX20 + bid
}

func volumeText(v string) string {
	if v == gapText {
		return zhX40
	}
	return zhX41 + v
}

// buildMatrix draws one cell per stored row. Rows over the schema limits (cells, distinct strikes, distinct
// expiries) are cut in the stored order; the note says how many.
func buildMatrix(rows []stockRow, chosen int) (matrixBlock, string, error) {
	m := matrixBlock{Expiries: []matrixExpiry{}, Strikes: []string{}, Cells: []matrixCell{}, Legend: matrixLegend}
	expiries := map[contracts.Day]int{}
	strikes := map[string]bool{}
	cut := 0
	for i, r := range rows {
		c := r.C
		if _, err := compareDecimal(c.Strike, c.Strike); err != nil {
			return m, "", fmt.Errorf("option_boards: strike of instrument %d: %w", c.InstrumentID, err)
		}
		_, haveExp := expiries[c.Expiry]
		if len(m.Cells) >= maxCells || (!haveExp && len(expiries) >= maxExpiries) || (!strikes[c.Strike] && len(strikes) >= maxStrikes) {
			cut++
			continue
		}
		if !haveExp {
			expiries[c.Expiry] = c.DTE
		}
		strikes[c.Strike] = true
		quoteGate, _ := gateStatus(r.Gates, gateQuote)
		events, _ := gateStatus(r.Gates, gateEvents)
		premium, delta, volume := premiumText(c.BidEod), deltaText(c.Delta), volumeText(r.Eod.Volume)
		if l := r.Live; l != nil {
			premium, delta, volume = premiumText(l.Bid), "Δ "+l.DeltaText(), volumeText(l.Volume)
		}
		cell := matrixCell{
			Key: cellKey(c.InstrumentID), Expiry: string(c.Expiry), Strike: c.Strike,
			YieldText: r.yieldText(), Premium: premium, Delta: delta, Volume: volume,
			Shade: "none", Star: c.RankInUnderlying != nil && *c.RankInUnderlying == 1,
			Out: false, Thin: quoteGate != gatePass, Earnings: events == gateBlock, Chosen: i == chosen, Quote: r.Quote,
		}
		if r.ok() {
			cell.Shade = "worth"
		}
		m.Cells = append(m.Cells, cell)
	}
	for e, dte := range expiries {
		text, err := expiryLabel(e, dte)
		if err != nil {
			return m, "", err
		}
		m.Expiries = append(m.Expiries, matrixExpiry{Expiry: string(e), Text: text})
	}
	sort.Slice(m.Expiries, func(a, b int) bool { return m.Expiries[a].Expiry < m.Expiries[b].Expiry })
	for s := range strikes {
		m.Strikes = append(m.Strikes, s)
	}
	sort.Slice(m.Strikes, func(a, b int) bool {
		c, _ := compareDecimal(m.Strikes[a], m.Strikes[b])
		if c == 0 {
			return m.Strikes[a] < m.Strikes[b]
		}
		return c < 0
	})
	note := ""
	if cut > 0 {
		note = fmt.Sprintf(". Matrix over the limit, %d contracts not shown", cut)
	}
	return m, note, nil
}

// matrixEmptyText is the one line shown in place of a matrix in which no
// cell has a yield.
func matrixEmptyText(day contracts.Day) string {
	return "No bid or spot price stored for " + string(day) + ", so no annualised yield to show"
}

// noYieldAnywhere is true when there are rows and none stores both a bid and a yield: the day has no price to judge.
func noYieldAnywhere(rows []stockRow) bool {
	for _, r := range rows {
		bid := r.C.BidEod
		if r.Live != nil {
			bid = r.Live.Bid
		}
		if hasBid(bid) && r.C.AnnualizedYield != nil {
			return false
		}
	}
	return len(rows) > 0
}
