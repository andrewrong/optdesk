package option_result_page

import (
	"context"
	"fmt"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/optionresultapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// barBasis is the basis of the daily bars the closes are read from.
const barBasis = "trades"

var (
	byUnderlyingHeaders = []string{hdrUnderlying, hdrCurrency, hdrCount, zhLit07, zhLit08}
	tradesHeaders       = []string{hdrUnderlying, hdrKind, hdrStrike, hdrExpiry, hdrOpened, hdrClosed, hdrEnding, zhLit07, zhLit08}
	earlyHeaders        = []string{hdrUnderlying, hdrKind, hdrStrike, hdrExpiry, hdrExpClose, hdrActual, hdrHold, hdrDiff}
)

// table is a block of rows of text; the front end only draws it.
type table struct {
	Title   string     `json:"title"`
	Note    string     `json:"note"`
	Headers []string   `json:"headers"`
	Rows    [][]string `json:"rows"`
}

// figure is one headline value with a note.
type figure struct {
	Title string `json:"title"`
	Value string `json:"value"`
	Note  string `json:"note"`
}

// earlyBlock is the table of the early closes and one summary line per currency.
type earlyBlock struct {
	table
	Summary []string `json:"summary"`
}

// reviewBlocks are the optional blocks of the page; a block with no data is nil and left out.
type reviewBlocks struct {
	ByUnderlying *table      `json:"by_underlying,omitempty"`
	WinRate      *figure     `json:"win_rate,omitempty"`
	Trades       *table      `json:"trades,omitempty"`
	EarlyVsHold  *earlyBlock `json:"early_vs_hold,omitempty"`
}

// review runs the review rule over the positions and writes the blocks.
func (c Config) review(ctx context.Context, ps []compute.LedgerPosition, day contracts.Day) (reviewBlocks, error) {
	closes, err := c.expiryCloses(ctx, ps, day)
	if err != nil {
		return reviewBlocks{}, err
	}
	rev := c.Review().Summarise(optionresultapi.Input{Positions: ps, Closes: closes, AsOf: day})
	return blocksOf(rev), nil
}

// earlyKeys are the (underlying, expiry day) pairs of the positions that were closed before an expiry that is
// past, once each, and the names of the underlyings in the order they appear.
func earlyKeys(ps []compute.LedgerPosition, day contracts.Day) (keys []optionresultapi.CloseKey, names []string) {
	seen, seenName := map[optionresultapi.CloseKey]bool{}, map[string]bool{}
	for _, p := range ps {
		exp := contracts.Day(p.Expiry)
		if p.Status != "closed" || p.Expiry == "" || p.ClosedOn >= exp || exp >= day {
			continue
		}
		k := optionresultapi.CloseKey{Underlying: p.Underlying, Day: exp}
		if seen[k] {
			continue
		}
		seen[k] = true
		keys = append(keys, k)
		if !seenName[p.Underlying] {
			seenName[p.Underlying] = true
			names = append(names, p.Underlying)
		}
	}
	return keys, names
}

// stockIDsOf maps each name that is exactly one stock to its instrument id.
func (c Config) stockIDsOf(ctx context.Context, names []string) (map[string]int64, error) {
	rows, err := c.StockIDs.StockIDs(ctx, names)
	if err != nil {
		return nil, fmt.Errorf("option_result_page: read stock ids: %w", err)
	}
	ids, count := map[string]int64{}, map[string]int{}
	for _, r := range rows {
		ids[r.Name] = r.InstrumentID
		count[r.Name]++
	}
	for n, k := range count {
		if k != 1 {
			delete(ids, n)
		}
	}
	return ids, nil
}

// expiryCloses reads the close of the underlying on the expiry day of every position that was closed before an
// expiry that is past. A name without exactly one stock, or a day without a bar, is absent: a gap.
func (c Config) expiryCloses(ctx context.Context, ps []compute.LedgerPosition, day contracts.Day) (map[optionresultapi.CloseKey]string, error) {
	out := map[optionresultapi.CloseKey]string{}
	keys, names := earlyKeys(ps, day)
	if c.Bars == nil || c.StockIDs == nil || len(keys) == 0 {
		return out, nil
	}
	ids, err := c.stockIDsOf(ctx, names)
	if err != nil {
		return nil, err
	}
	for _, k := range keys {
		id, ok := ids[k.Underlying]
		if !ok {
			continue
		}
		bars, err := c.Bars.PriceBars(ctx, id, barBasis, k.Day, k.Day)
		if err != nil {
			return nil, fmt.Errorf("option_result_page: read price bars of %s: %w", k.Underlying, err)
		}
		for _, b := range bars {
			if contracts.Day(b.SessionDay.Format(time.DateOnly)) == k.Day && b.Close != "" {
				out[k] = b.Close
			}
		}
	}
	return out, nil
}

func blocksOf(rev optionresultapi.Review) reviewBlocks {
	var b reviewBlocks
	if len(rev.ByUnderlying) > 0 {
		t := table{Title: byUnderlyingTitle, Note: byUnderlyingNote, Headers: byUnderlyingHeaders, Rows: [][]string{}}
		for _, r := range rev.ByUnderlying {
			t.Rows = append(t.Rows, []string{r.Underlying, r.Currency, itoa(r.Count),
				moneyText(r.Premium, r.Currency), moneyText(r.Realized, r.Currency)})
		}
		b.ByUnderlying = &t
	}
	if rev.WinRate.Closed > 0 {
		b.WinRate = winRateOf(rev.WinRate)
	}
	if len(rev.Trades) > 0 {
		t := table{Title: tradesTitle, Note: tradesNote, Headers: tradesHeaders, Rows: [][]string{}}
		for _, r := range rev.Trades {
			t.Rows = append(t.Rows, []string{r.Underlying, rightName(r.Right), r.Strike, r.Expiry, string(r.OpenedOn),
				string(r.ClosedOn), statusText(r.Ending), moneyText(r.Premium, r.Currency), moneyText(r.Realized, r.Currency)})
		}
		b.Trades = &t
	}
	if len(rev.EarlyVsHold.Trades) > 0 {
		b.EarlyVsHold = earlyOf(rev.EarlyVsHold)
	}
	return b
}

func winRateOf(w optionresultapi.WinRate) *figure {
	v, err := percent(w.Rate)
	if err != nil {
		v = gapText
	}
	note := winRateHead + itoa(w.Closed) + winRateMid + itoa(w.Wins) + winRateTail
	if w.Small {
		note += smallSampleNote
	}
	return &figure{Title: winRateTitle, Value: v, Note: note}
}

func earlyOf(e optionresultapi.EarlyVsHold) *earlyBlock {
	t := table{Title: earlyTitle, Note: earlyNote, Headers: earlyHeaders, Rows: [][]string{}}
	for _, r := range e.Trades {
		row := []string{r.Underlying, rightName(r.Right), r.Strike, r.Expiry, gapCell, moneyText(r.Realized, r.Currency), gapCell, gapCell}
		if !r.Gap {
			row[4], row[6], row[7] = priceText(r.Close, r.Currency), moneyText(r.Hold, r.Currency), moneyText(r.Diff, r.Currency)
		}
		t.Rows = append(t.Rows, row)
	}
	out := &earlyBlock{table: t, Summary: []string{}}
	for _, s := range e.Totals {
		out.Summary = append(out.Summary, summaryLine(s))
	}
	if e.Gaps > 0 {
		out.Summary = append(out.Summary, itoa(e.Gaps)+earlyGapText)
	}
	return out
}

func summaryLine(s optionresultapi.EarlyTotal) string {
	lead, amount := earlyMore, s.Diff
	switch {
	case len(s.Diff) > 0 && s.Diff[0] == '-':
		lead, amount = earlyLess, s.Diff[1:]
	case moneyText(s.Diff, s.Currency) == moneyText("0", s.Currency):
		lead = earlyEven
	}
	return lead + moneyText(amount, s.Currency) + earlyCountOpen + itoa(s.Count) + earlyCountClose
}

func rightName(r string) string {
	switch r {
	case "P":
		return "put"
	case "C":
		return "call"
	}
	return r
}
