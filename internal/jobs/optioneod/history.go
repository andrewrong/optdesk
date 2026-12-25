package optioneod

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// lookbackPerDay bounds the calendar days searched for one trading day, so that weekends and the longest holidays of
// either market are passed over.
const lookbackPerDay = 4

// silent reports whether no field of the contract arrived and no error was answered. A frozen or delayed quote
// (market data type 2 to 4) is not today's and says nothing.
func silent(r contracts.OptionEod) bool {
	if r.Status != statusNoQuote || r.ErrorCode != nil || (r.MarketDataType >= 2 && r.MarketDataType <= 4) {
		return false
	}
	for _, v := range []*float64{r.Bid, r.Ask, r.BidSize, r.AskSize, r.Last, r.Volume, r.OpenInterest, r.IvDecimal,
		r.Delta, r.Gamma, r.ThetaPerCalendarDay, r.VegaPerVolPoint} {
		if v != nil {
			return false
		}
	}
	return true
}

// quotedBefore says, by instrument id, whether the stored rows of the underlying's last history_days trading days had
// a bid or an ask. A trading day is a day with a stored row of the underlying. An instrument with no row, or only
// error rows, is not in the map.
func (r *runState) quotedBefore(ctx context.Context, undID int64) (map[int]bool, error) {
	days := r.j.m.HistoryDays
	from := r.dayTime.AddDate(0, 0, -days*lookbackPerDay).Format(time.DateOnly)
	to := r.dayTime.AddDate(0, 0, -1).Format(time.DateOnly)
	rows, err := r.j.history.OptionEod(ctx, undID, contracts.Day(from), contracts.Day(to))
	if err != nil {
		return nil, fmt.Errorf("quote history: %w", err)
	}
	var trading []time.Time
	for _, row := range rows {
		trading = append(trading, row.SessionDay.Time)
	}
	slices.SortFunc(trading, func(a, b time.Time) int { return b.Compare(a) })
	trading = slices.CompactFunc(trading, time.Time.Equal)
	trading = trading[:min(days, len(trading))]
	quoted := map[int]bool{}
	for _, row := range rows {
		if row.Status == statusError || row.SessionDay.Before(trading[len(trading)-1]) {
			continue
		}
		quoted[row.InstrumentID] = quoted[row.InstrumentID] || row.Bid != nil || row.Ask != nil
	}
	return quoted, nil
}

// markUnquoted gives every silent row of a contract nobody quotes the code NO_QUOTE, in place. The history is read
// once per key; when it cannot be read the silent contracts stay unanswered.
func (r *runState) markUnquoted(ctx context.Context, rows []contracts.OptionEod, tl *tally) {
	if r.j.history == nil || r.j.m.AnsweredShare == 0 || r.j.m.HistoryDays == 0 || !slices.ContainsFunc(rows, silent) {
		return
	}
	if tl.quoted == nil {
		quoted, err := r.quotedBefore(ctx, r.underID)
		if err != nil {
			r.j.log().Warn("optioneod: silent contracts stay unanswered", "job", r.j.m.ID, "err", err.Error())
			quoted = map[int]bool{}
		}
		tl.quoted = quoted
	}
	for i := range rows {
		if q, stored := tl.quoted[rows[i].InstrumentID]; stored && !q && silent(rows[i]) {
			code := codeNoQuote
			rows[i].ErrorCode = &code
		}
	}
}
