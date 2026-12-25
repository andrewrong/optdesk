package optionopen

import (
	"context"
	"fmt"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/openquote"
)

// lookbackPerDay bounds the calendar days searched for one trading day, so that weekends and the longest holidays of
// either market are passed over.
const lookbackPerDay = 4

// flushFunc writes rows of the store.
type flushFunc = func(context.Context, []contracts.OptionOpen) error

// quoteHistory says which silent contracts of a key nobody quotes: those whose stored rows of the same slot in the
// last trading days never had a bid or an ask. A trading day is a weekday with a stored row of a contract of the key.
type quoteHistory struct {
	reader openquote.OptionOpenSlotReader
	slot   string
	days   int
	ids    []int64 // the contracts of the items of the key: their rows tell the trading days
}

// isSilent reports whether no field of the contract arrived and no error was answered.
func isSilent(r contracts.OptionOpen) bool {
	return isEmptyRow(r) && (r.MarketDataType < 2 || r.MarketDataType > 4) && r.Bid == nil && r.Ask == nil && r.Last == nil &&
		r.BidSize == nil && r.AskSize == nil && r.Volume == nil && r.IvDecimal == nil && r.Delta == nil
}

// mark gives every silent row of a contract nobody quotes the code NO_QUOTE, in place. A contract with no stored row
// in the window stays unanswered.
func (h quoteHistory) mark(ctx context.Context, rows []contracts.OptionOpen) error {
	var silentIDs []int64
	for _, r := range rows {
		if isSilent(r) {
			silentIDs = append(silentIDs, int64(r.InstrumentID))
		}
	}
	if len(silentIDs) == 0 {
		return nil
	}
	ids := append(silentIDs, h.ids...)
	day := rows[0].SessionDay.Time
	stored, quoted := map[int]bool{}, map[int]bool{}
	for back, found := 1, 0; back <= h.days*lookbackPerDay && found < h.days; back++ {
		d := day.AddDate(0, 0, -back)
		if d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
			continue
		}
		past, err := h.reader.OptionOpenSlot(ctx, contracts.Day(d.Format(time.DateOnly)), h.slot, ids)
		if err != nil {
			return fmt.Errorf("quote history of %s: %w", d.Format(time.DateOnly), err)
		}
		if len(past) > 0 {
			found++
		}
		for _, r := range past {
			// A row never asked says nothing about the quotes of its contract.
			if r.Status == stDeferred || r.Status == stDisconnected {
				continue
			}
			stored[r.InstrumentID] = true
			quoted[r.InstrumentID] = quoted[r.InstrumentID] || r.Bid != nil || r.Ask != nil
		}
	}
	for i, r := range rows {
		if isSilent(r) && stored[r.InstrumentID] && !quoted[r.InstrumentID] {
			code := codeNoQuote
			rows[i].ErrorCode = &code
		}
	}
	return nil
}

// writeMarked is the Flush of the core: it marks the rows from the history, then writes them.
func (h quoteHistory) writeMarked(write flushFunc) flushFunc {
	return func(ctx context.Context, rows []contracts.OptionOpen) error {
		if err := h.mark(ctx, rows); err != nil {
			return err
		}
		return write(ctx, rows)
	}
}
