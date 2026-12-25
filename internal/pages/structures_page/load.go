package structures_page

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/pages/shared"
	"github.com/andrewrong/optdesk/internal/store"
)

// The parameters of the page. The compare constants are those of optionstruct (Decision 13); a pages
// package may not import that package, so they are named again here.
const (
	calendarID         = instrumentclass.CalendarUS
	sessionLookback    = 60 // calendar days of session days to read
	quoteLookback      = 14 // calendar days of option_eod rows to read
	markMaxAgeSessions = 5
	captureTarget      = "0.50"
	exitDTE            = 21
	commissionDays     = 30
	captureMaxProbe    = 4 // session days probed for the newest capture
	termsBatch         = 500
	reportLookback     = 14 // calendar days an earnings observation is searched back
	defendDelta        = "0.5"
	defendLossMultiple = "2"
	longHoldOpenDTE    = 180
)

// load reads everything Evaluate needs through the readers of c, and the picked close of each held
// underlying that has one. Ledger and Sessions are not nil.
func (c Config) load(ctx context.Context, alias string, day contracts.Day) (compute.StructureInput, map[string]shared.Close, error) {
	in, closes, _, _, err := c.loadIDs(ctx, alias, day)
	return in, closes, err
}

// loadIDs is load that also gives the instrument id of each held underlying it found (absent: none) and the
// names of the legs suspected closed, which in.Positions no longer holds.
func (c Config) loadIDs(ctx context.Context, alias string, day contracts.Day) (compute.StructureInput,
	map[string]shared.Close, map[string]int64, []string, error) {
	in := compute.StructureInput{Alias: alias, AsOf: day}
	if c.Ledgers == nil || c.Structures == nil {
		return in, nil, nil, nil, errors.New("structures_page: no rule constructors")
	}
	trades, err := c.trades(ctx, alias)
	if err != nil {
		return in, nil, nil, nil, err
	}
	in.SessionDays, err = c.sessionDays(ctx, day)
	if err != nil {
		return in, nil, nil, nil, err
	}
	res := c.Ledgers().Replay(compute.LedgerInput{Alias: alias, Trades: trades, SessionDays: in.SessionDays, AsOf: day},
		compute.LedgerParams{MarkMaxAgeSessions: markMaxAgeSessions})
	var closed []string
	in.Positions, closed = c.StillHeld.Apply(ctx, alias, day, res.Positions)
	in.Cycles = res.Cycles
	if err := c.capture(ctx, alias, &in); err != nil {
		return in, nil, nil, nil, err
	}
	stocks, err := c.stockIDs(ctx, in.Positions)
	if err != nil {
		return in, nil, nil, nil, err
	}
	var closes map[string]shared.Close
	in.Quotes, closes, err = c.quotes(ctx, in.Positions, stocks, day)
	if err != nil {
		return in, closes, stocks, closed, err
	}
	in.Earnings, err = c.earnings(ctx, in.Positions, day)
	return in, closes, stocks, closed, err
}

// structureParams are the parameters of Evaluate; the numbers are those of optionstruct (Decision 13 and the
// defend side), named again here.
func structureParams() compute.StructureParams {
	return compute.StructureParams{MarkMaxAgeSessions: markMaxAgeSessions, CaptureTarget: captureTarget,
		ExitDTE: exitDTE, CommissionDays: commissionDays, DefendDelta: defendDelta,
		DefendLossMultiple: defendLossMultiple, LongHoldOpenDTE: longHoldOpenDTE}
}

// earnings is the next listed report day of each open underlying, through the issuer of its row in the
// underlying reader; either reader nil, or a symbol without issuer or report, leaves it out.
func (c Config) earnings(ctx context.Context, ps []compute.LedgerPosition, day contracts.Day) (map[string]contracts.Day, error) {
	if c.Earnings == nil || c.Underlying == nil {
		return nil, nil
	}
	issuers, err := c.issuers(ctx)
	if err != nil {
		return nil, err
	}
	from, err := shiftDay(day, -reportLookback)
	if err != nil {
		return nil, err
	}
	out := map[string]contracts.Day{}
	for _, p := range ps {
		issuer := issuers[p.Underlying]
		if p.Status != "open" || issuer == "" || out[p.Underlying] != "" {
			continue
		}
		rows, err := c.Earnings.EarningsDates(ctx, issuer, from, day)
		if err != nil {
			return nil, fmt.Errorf("structures_page: read earnings of %s: %w", p.Underlying, err)
		}
		if d := nextReport(rows, day); d != "" {
			out[p.Underlying] = d
		}
	}
	return out, nil
}

func (c Config) issuers(ctx context.Context) (map[string]string, error) {
	rows, err := c.Underlying.Current(ctx)
	if err != nil {
		return nil, fmt.Errorf("structures_page: read underlyings: %w", err)
	}
	out := map[string]string{}
	for _, r := range rows {
		if _, seen := out[r.Symbol]; !seen && r.Issuer != "" {
			out[r.Symbol] = r.Issuer
		}
	}
	return out, nil
}

// nextReport is the newest listed report day of rows that is not before day, "" when none.
func nextReport(rows []contracts.EarningsDate, day contracts.Day) contracts.Day {
	for _, r := range slices.Backward(rows) {
		if string(r.Status) != "listed" || r.ReportDate == nil {
			continue
		}
		if d := contracts.Day(r.ReportDate.Format(dayLayout)); d >= day {
			return d
		}
	}
	return ""
}

func (c Config) trades(ctx context.Context, alias string) ([]compute.LedgerTrade, error) {
	rows, err := c.Ledger.FlexTradeRows(ctx, alias)
	if err != nil {
		return nil, fmt.Errorf("structures_page: read ledger: %w", err)
	}
	out := make([]compute.LedgerTrade, 0, len(rows))
	for _, r := range rows {
		attrs := map[string]string{}
		if err := json.Unmarshal([]byte(r.Attributes), &attrs); err != nil {
			return nil, fmt.Errorf("structures_page: ledger row %s: %w", r.TransactionID, err)
		}
		out = append(out, compute.LedgerTrade{TransactionID: r.TransactionID, Revision: r.Revision, Attributes: attrs})
	}
	return out, nil
}

func (c Config) sessionDays(ctx context.Context, day contracts.Day) ([]contracts.Day, error) {
	from, err := shiftDay(day, -sessionLookback)
	if err != nil {
		return nil, fmt.Errorf("structures_page: bad day %q: %w", day, err)
	}
	rows, err := c.Sessions.SessionDays(ctx, calendarID, from, day)
	if err != nil {
		return nil, fmt.Errorf("structures_page: read session days: %w", err)
	}
	out := make([]contracts.Day, 0, len(rows))
	for _, r := range rows {
		if r.IsSession {
			out = append(out, contracts.Day(r.SessionDay.Format(dayLayout)))
		}
	}
	return out, nil
}

// capture reads the newest capture among the last session days: its option rows are the held list.
func (c Config) capture(ctx context.Context, alias string, in *compute.StructureInput) error {
	if c.Account == nil {
		return nil
	}
	days := in.SessionDays
	for i := len(days) - 1; i >= 0 && i >= len(days)-captureMaxProbe; i-- {
		rows, err := c.Account.Positions(ctx, alias, string(days[i]))
		if err != nil {
			return fmt.Errorf("structures_page: read positions: %w", err)
		}
		if len(rows) == 0 {
			continue
		}
		in.HeldDay = days[i]
		for _, p := range rows {
			if strings.ToUpper(p.SecType) == "OPTION" {
				in.Held = append(in.Held, compute.HeldOption{Underlying: p.Symbol, Right: rightLetter(p.Right),
					Strike: p.Strike, Expiry: p.Expiry, Quantity: p.Quantity})
			}
		}
		return nil
	}
	return nil
}

func rightLetter(r string) string {
	if r == "" {
		return ""
	}
	return strings.ToUpper(r[:1])
}

// quotes reads the newest option_eod row of each contract of the held underlyings and matches it to its
// terms. stocks gives the instrument id of each held underlying (see stockIDs); an underlying without one has
// no quotes.
func (c Config) quotes(ctx context.Context, ps []compute.LedgerPosition, stocks map[string]int64,
	day contracts.Day) ([]compute.StructureQuote, map[string]shared.Close, error) {
	if c.Eod == nil || c.Terms == nil {
		return nil, nil, nil
	}
	from, err := shiftDay(day, -quoteLookback)
	if err != nil {
		return nil, nil, err
	}
	newest := map[int]contracts.OptionEod{}
	under := map[int]string{}
	var ids []int // instrument ids in order of first sight
	seen := map[string]bool{}
	closes := map[string]shared.Close{}
	for _, p := range ps {
		if p.Status != "open" || seen[p.Underlying] || stocks[p.Underlying] == 0 {
			continue
		}
		seen[p.Underlying] = true
		rows, err := c.Eod.OptionEod(ctx, stocks[p.Underlying], from, day)
		if err != nil {
			return nil, nil, fmt.Errorf("structures_page: read option_eod: %w", err)
		}
		if err := c.pickClose(ctx, stocks[p.Underlying], p.Underlying, rows, day, closes); err != nil {
			return nil, nil, err
		}
		for _, r := range rows {
			old, ok := newest[r.InstrumentID]
			if !ok {
				ids = append(ids, r.InstrumentID)
			}
			if !ok || old.SessionDay.Format(dayLayout) <= r.SessionDay.Format(dayLayout) {
				newest[r.InstrumentID] = r
				under[r.InstrumentID] = p.Underlying
			}
		}
	}
	out, err := c.quotesOfRows(ctx, ids, under, newest, closes)
	if err != nil {
		return nil, nil, err
	}
	return out, closes, nil
}

// quotesOfRows matches the newest row of each instrument id to its terms, in batches, and gives the quote of
// each with the picked close of its underlying.
func (c Config) quotesOfRows(ctx context.Context, ids []int, under map[int]string, newest map[int]contracts.OptionEod,
	closes map[string]shared.Close) ([]compute.StructureQuote, error) {
	var out []compute.StructureQuote
	for lo := 0; lo < len(ids); lo += termsBatch {
		hi := min(lo+termsBatch, len(ids))
		batch := make([]int64, 0, hi-lo)
		for _, id := range ids[lo:hi] {
			batch = append(batch, int64(id))
		}
		terms, err := c.Terms.OptionTerms(ctx, batch)
		if err != nil {
			return nil, fmt.Errorf("structures_page: read option terms: %w", err)
		}
		for _, t := range terms {
			q := quoteOf(under[int(t.InstrumentID)], t, newest[int(t.InstrumentID)])
			q.UnderlyingClose = closes[q.Underlying].Price
			out = append(out, q)
		}
	}
	return out, nil
}

// pickClose adds to closes the picked close of the underlying sym (instrument id) on day.
func (c Config) pickClose(ctx context.Context, id int64, sym string, rows []contracts.OptionEod, day contracts.Day,
	closes map[string]shared.Close) error {
	src, err := shared.SourceOf(ctx, c.Bars, id, rows, day)
	if err != nil {
		return fmt.Errorf("structures_page: read price bars of %s: %w", sym, err)
	}
	if cl, ok := shared.Pick(src, day); ok {
		closes[sym] = cl
	}
	return nil
}

// stockIDs maps the symbol of each open position to the instrument id of the stock of that name. A symbol that
// gives no row, or a name held by two rows, is absent: its structures have no quotes. A nil StockIDs gives none.
func (c Config) stockIDs(ctx context.Context, ps []compute.LedgerPosition) (map[string]int64, error) {
	out := map[string]int64{}
	if c.StockIDs == nil {
		return out, nil
	}
	var names []string
	seen := map[string]bool{}
	for _, p := range ps {
		if p.Status == "open" && !seen[p.Underlying] {
			seen[p.Underlying] = true
			names = append(names, p.Underlying)
		}
	}
	if len(names) == 0 {
		return out, nil
	}
	rows, err := c.StockIDs.StockIDs(ctx, names)
	if err != nil {
		return nil, fmt.Errorf("structures_page: read stock ids: %w", err)
	}
	count := map[string]int{}
	for _, r := range rows {
		count[r.Name]++
		out[r.Name] = r.InstrumentID
	}
	for n, k := range count {
		if k != 1 {
			delete(out, n)
		}
	}
	return out, nil
}

// quoteOf is the stored row as decimal text, shortest exact form; an absent value stays empty.
func quoteOf(underlying string, t store.OptionTerms, r contracts.OptionEod) compute.StructureQuote {
	q := compute.StructureQuote{Underlying: underlying, Right: rightLetter(t.Right), Strike: t.Strike,
		Expiry: string(t.ExpirationDate), Day: contracts.Day(r.SessionDay.Format(dayLayout))}
	if v := r.Bid; v != nil {
		q.Bid = strconv.FormatFloat(*v, 'f', -1, 64)
	}
	if v := r.Ask; v != nil {
		q.Ask = strconv.FormatFloat(*v, 'f', -1, 64)
	}
	if v := r.Delta; v != nil {
		q.Delta = strconv.FormatFloat(*v, 'f', -1, 64)
	}
	if v := r.Gamma; v != nil {
		q.Gamma = strconv.FormatFloat(*v, 'f', -1, 64)
	}
	if v := r.ThetaPerCalendarDay; v != nil {
		q.Theta = strconv.FormatFloat(*v, 'f', -1, 64)
	}
	if v := r.VegaPerVolPoint; v != nil {
		q.Vega = strconv.FormatFloat(*v, 'f', -1, 64)
	}
	return q
}
