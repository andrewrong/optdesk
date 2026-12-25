package option_tracking_page

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/trackapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/shared"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/bar"
)

// gaps are the named gaps of one gather: a reader that is nil gives its gap, in the order
// they are found. Design: docs/design/option-tracking.md#Decisions (Decisions 2, 3, 6, 7, 8, 11).
type gaps []string

const (
	gapNoReader     = "no_reader"     // Config.Ledger is nil
	gapNoFlexRows   = "no_flex_rows"  // the alias has no stored Flex row
	gapNoSessions   = "no_sessions"   // Config.Sessions is nil
	gapNoEodReaders = "no_eod_reader" // one of Eod, Catalog, Names or Terms is nil
	gapNoCandidates = "no_candidates" // Config.Candidates is nil
	gapNoNames      = "no_names"      // Config.Names is nil, so the events have no symbol
	gapNoAccount    = "no_account"    // Config.Account is nil

	dayLayout       = "2006-01-02"
	chunkSize       = 500
	sessionSpanDays = 366
	eventLookback   = 7
	heldLookback    = 6
	quoteExtraDays  = 5
)

const kindHeldCallGuard = "held_call_guard"

var eventKinds = []string{"short_put", "covered_call", kindHeldCallGuard}

// gather reads everything the tracker needs for one alias on day and maps it to text. It does
// no arithmetic. A nil reader is a gap; a reader error is returned. The second result is the picked
// close of each held underlying that has one, by symbol.
func gather(ctx context.Context, c Config, alias string, day contracts.Day) (trackapi.TrackInput, map[string]shared.Close, gaps, error) {
	in := trackapi.TrackInput{Alias: alias, AsOf: day}
	var gs gaps
	var closes map[string]shared.Close
	d, err := time.Parse(dayLayout, string(day))
	if err != nil {
		return in, nil, nil, fmt.Errorf("option_tracking_page: build day %q: %w", day, err)
	}
	if c.Ledger == nil {
		gs = append(gs, gapNoReader)
	}
	if c.Sessions == nil {
		gs = append(gs, gapNoSessions)
	} else if in.SessionDays, err = sessionDays(ctx, c, d, day); err != nil {
		return in, closes, gs, err
	}
	if c.Ledger != nil {
		trades, err := tradesOf(ctx, c.Ledger, alias)
		if err != nil {
			return in, closes, gs, err
		}
		if len(trades) == 0 {
			gs = append(gs, gapNoFlexRows)
		} else {
			if c.Replay == nil {
				return in, closes, gs, fmt.Errorf("option_tracking_page: nil replay")
			}
			in.Positions = c.Replay.Replay(compute.LedgerInput{Alias: alias, Trades: trades, SessionDays: in.SessionDays, AsOf: day},
				compute.LedgerParams{MarkMaxAgeSessions: c.Params.MarkMaxAgeSessions}).Positions
		}
	}
	if c.Eod == nil || c.Catalog == nil || c.Names == nil || c.Terms == nil {
		gs = append(gs, gapNoEodReaders)
	} else if in.Quotes, closes, err = quotesOf(ctx, c, d, in.Positions); err != nil {
		return in, closes, gs, err
	}
	if in.Quotes, err = withMarks(ctx, c, alias, day, in, closes); err != nil {
		return in, closes, gs, err
	}
	if c.Candidates == nil {
		gs = append(gs, gapNoCandidates)
	} else if c.Names == nil {
		gs = append(gs, gapNoNames)
	} else if in.Events, err = eventsOf(ctx, c, alias, d, openSymbols(in.Positions)); err != nil {
		return in, closes, gs, err
	}
	if c.Account == nil {
		gs = append(gs, gapNoAccount)
	} else if in.Held, in.HeldKnown, err = heldOf(ctx, c.Account, alias, d); err != nil {
		return in, closes, gs, err
	}
	return in, closes, gs, nil
}

// withMarks is in.Quotes followed by the quotes of the position marks; a nil Config.Marks adds none.
func withMarks(ctx context.Context, c Config, alias string, day contracts.Day, in trackapi.TrackInput,
	closes map[string]shared.Close) ([]trackapi.TrackQuote, error) {
	if c.Marks == nil {
		return in.Quotes, nil
	}
	mq, err := markQuotes(ctx, c, alias, day, in.Positions)
	for i := range mq {
		mq[i].UnderlyingClose = closes[mq[i].Underlying].Price
	}
	return append(in.Quotes, mq...), err
}

func dayText(d time.Time, back int) contracts.Day {
	return contracts.Day(d.AddDate(0, 0, -back).Format(dayLayout))
}

func sessionDays(ctx context.Context, c Config, d time.Time, day contracts.Day) ([]contracts.Day, error) {
	rows, err := c.Sessions.SessionDays(ctx, c.CalendarID, dayText(d, sessionSpanDays), day)
	if err != nil {
		return nil, fmt.Errorf("option_tracking_page: read session days: %w", err)
	}
	var out []contracts.Day
	for _, s := range rows {
		if s.IsSession {
			out = append(out, contracts.Day(s.SessionDay.Format(dayLayout)))
		}
	}
	return out, nil
}

func tradesOf(ctx context.Context, r store.OptionLedgerReader, alias string) ([]compute.LedgerTrade, error) {
	rows, err := r.FlexTradeRows(ctx, alias)
	if err != nil {
		return nil, fmt.Errorf("option_tracking_page: read trades of %s: %w", alias, err)
	}
	out := make([]compute.LedgerTrade, 0, len(rows))
	for _, r := range rows {
		var m map[string]string
		if err := json.Unmarshal([]byte(r.Attributes), &m); err != nil {
			return nil, fmt.Errorf("option_tracking_page: attributes of %s: %w", r.TransactionID, err)
		}
		out = append(out, compute.LedgerTrade{TransactionID: r.TransactionID, Revision: r.Revision, Attributes: m})
	}
	return out, nil
}

// chunks splits ids into slices of at most chunkSize.
func chunks(ids []int64) [][]int64 {
	var out [][]int64
	for len(ids) > chunkSize {
		out = append(out, ids[:chunkSize])
		ids = ids[chunkSize:]
	}
	if len(ids) > 0 {
		out = append(out, ids)
	}
	return out
}

// decimalText is the one place a stored float of option_eod becomes decimal text. Nil, NaN and
// infinity give the empty text.
func decimalText(v *float64) string {
	if v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) {
		return ""
	}
	return strconv.FormatFloat(*v, 'f', -1, 64)
}

// side is C or P for a stored right (C, P, call or put).
func side(r string) string {
	switch strings.ToLower(r) {
	case "c", "call":
		return "C"
	case "p", "put":
		return "P"
	}
	return r
}

// strikeKey is the strike text without trailing zeros of its fraction, so 150.00 and 150 meet.
func strikeKey(s string) string {
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	return s
}

type contractKey struct{ underlying, expiry, strike, right string }

// openSymbols is the underlying symbol of each open position.
func openSymbols(positions []compute.LedgerPosition) map[string]bool {
	out := map[string]bool{}
	for _, p := range positions {
		if p.Status == "open" {
			out[p.Underlying] = true
		}
	}
	return out
}

// underlyingIDs finds the option_eod underlying ids whose name is the symbol of an open position.
func underlyingIDs(ctx context.Context, c Config, since contracts.Day, symbols map[string]bool) ([]int64, map[int64]string, error) {
	latest, err := c.Catalog.OptionEodLatest(ctx, since)
	if err != nil {
		return nil, nil, fmt.Errorf("option_tracking_page: read option_eod catalog: %w", err)
	}
	ids := make([]int64, 0, len(latest))
	for _, l := range latest {
		ids = append(ids, l.UnderlyingID)
	}
	var out []int64
	names := map[int64]string{}
	for _, ch := range chunks(ids) {
		rows, err := c.Names.InstrumentNames(ctx, ch)
		if err != nil {
			return nil, nil, fmt.Errorf("option_tracking_page: read instrument names: %w", err)
		}
		for _, n := range rows {
			if symbols[n.Name] {
				out = append(out, n.InstrumentID)
				names[n.InstrumentID] = n.Name
			}
		}
	}
	return out, names, nil
}

// termsOf reads the current terms of the instruments of rows, in chunks of 500.
func termsOf(ctx context.Context, r store.OptionTermsReader, rows []contracts.OptionEod) (map[int64]store.OptionTerms, error) {
	var instruments []int64
	seen := map[int]bool{}
	for _, row := range rows {
		if !seen[row.InstrumentID] {
			seen[row.InstrumentID] = true
			instruments = append(instruments, int64(row.InstrumentID))
		}
	}
	terms := map[int64]store.OptionTerms{}
	for _, ch := range chunks(instruments) {
		got, err := r.OptionTerms(ctx, ch)
		if err != nil {
			return nil, fmt.Errorf("option_tracking_page: read option terms: %w", err)
		}
		for _, t := range got {
			terms[t.InstrumentID] = t
		}
	}
	return terms, nil
}

func quotesOf(ctx context.Context, c Config, d time.Time, positions []compute.LedgerPosition) ([]trackapi.TrackQuote, map[string]shared.Close, error) {
	symbols := openSymbols(positions)
	wanted := map[contractKey]bool{}
	for _, p := range positions {
		if p.Status != "open" {
			continue
		}
		wanted[contractKey{p.Underlying, p.Expiry, strikeKey(p.Strike), side(p.Right)}] = true
	}
	if len(symbols) == 0 {
		return nil, nil, nil
	}
	from := dayText(d, c.Params.MarkMaxAgeSessions+quoteExtraDays)
	to := dayText(d, 0)
	ids, names, err := underlyingIDs(ctx, c, from, symbols)
	if err != nil {
		return nil, nil, err
	}
	var rows []contracts.OptionEod
	underOf := map[int]string{}
	closes := map[string]shared.Close{}
	for _, id := range ids {
		got, err := c.Eod.OptionEod(ctx, id, from, to)
		if err != nil {
			return nil, nil, fmt.Errorf("option_tracking_page: read option_eod of %d: %w", id, err)
		}
		if err := pickClose(ctx, c.Bars, id, names[id], got, to, closes); err != nil {
			return nil, nil, err
		}
		for _, r := range got {
			underOf[r.InstrumentID] = names[id]
		}
		rows = append(rows, got...)
	}
	terms, err := termsOf(ctx, c.Terms, rows)
	if err != nil {
		return nil, nil, err
	}
	newest := map[contractKey]trackapi.TrackQuote{}
	var order []contractKey
	for _, r := range rows {
		t, ok := terms[int64(r.InstrumentID)]
		if !ok {
			continue
		}
		k := contractKey{underOf[r.InstrumentID], string(t.ExpirationDate), strikeKey(t.Strike), side(t.Right)}
		if !wanted[k] {
			continue
		}
		q := trackapi.TrackQuote{Underlying: k.underlying, Expiry: t.ExpirationDate, Strike: t.Strike, Right: side(t.Right),
			Day: contracts.Day(r.SessionDay.Format(dayLayout)), Bid: decimalText(r.Bid), Ask: decimalText(r.Ask),
			UnderlyingClose: closes[k.underlying].Price, Delta: decimalText(r.Delta), Iv: decimalText(r.IvDecimal)}
		old, had := newest[k]
		if !had {
			order = append(order, k)
		}
		if !had || q.Day >= old.Day {
			newest[k] = q
		}
	}
	out := make([]trackapi.TrackQuote, 0, len(order))
	for _, k := range order {
		out = append(out, newest[k])
	}
	return out, closes, nil
}

// pickClose adds to closes the picked close of the underlying sym (instrument id) on day from its option_eod rows
// and, when bars is set, its trades bars.
func pickClose(ctx context.Context, bars bar.PriceBarReader, id int64, sym string, rows []contracts.OptionEod,
	day contracts.Day, closes map[string]shared.Close) error {
	src, err := shared.SourceOf(ctx, bars, id, rows, day)
	if err != nil {
		return fmt.Errorf("option_tracking_page: read price bars of %s: %w", sym, err)
	}
	if cl, ok := shared.Pick(src, day); ok {
		closes[sym] = cl
	}
	return nil
}

type gateResult struct {
	Status string `json:"status"`
	Reason string `json:"reason"`
}

// guardReason is the reason of the first gate of the stored JSON text that is not passing.
func guardReason(text string) string {
	var gates []gateResult
	if json.Unmarshal([]byte(text), &gates) != nil {
		return ""
	}
	for _, g := range gates {
		if g.Reason != "" && g.Status != "pass" && g.Status != "ok" {
			return g.Reason
		}
	}
	return ""
}

func deref[T ~string](p *T) T {
	if p == nil {
		return ""
	}
	return *p
}

// symbolsOf reads the names of ids in chunks of 500: instrument id to symbol.
func symbolsOf(ctx context.Context, r store.InstrumentNameReader, ids []int64) (map[int64]string, error) {
	out := map[int64]string{}
	for _, ch := range chunks(ids) {
		rows, err := r.InstrumentNames(ctx, ch)
		if err != nil {
			return nil, fmt.Errorf("option_tracking_page: read instrument names: %w", err)
		}
		for _, n := range rows {
			out[n.InstrumentID] = n.Name
		}
	}
	return out, nil
}

// eventsOf maps the stored candidate rows of the day and the 7 days before it. The underlying of a
// row is its symbol, found through the name of its UnderlyingID; a row without a name is left out. With a range
// reader only the rows of the held symbols are read, in one call; else every row of each day and kind. The
// tracker reads the events of open positions only, so with no held symbol nothing is read.
func eventsOf(ctx context.Context, c Config, alias string, d time.Time, held map[string]bool) ([]trackapi.TrackEvent, error) {
	if len(held) == 0 {
		return nil, nil
	}
	read := everyRow
	if c.Range != nil {
		read = heldRows
	}
	rows, symbols, err := read(ctx, c, d, held)
	if err != nil {
		return nil, err
	}
	rows = slices.DeleteFunc(rows, func(r store.Candidate) bool { return r.Kind == kindHeldCallGuard && r.Alias != alias })
	var out []trackapi.TrackEvent
	for _, c := range rows {
		sym, ok := symbols[int64(c.UnderlyingID)]
		if !ok {
			continue
		}
		e := trackapi.TrackEvent{Underlying: sym, Expiry: c.Expiry, Strike: c.Strike, Right: side(c.Right),
			Kind: c.Kind, Day: c.SessionDay, NextEarnings: deref(c.NextEarnings), EarningsState: c.EarningsState,
			NextExDate: deref(c.NextExDate), ExAmount: deref(c.ExAmount)}
		if c.Kind == kindHeldCallGuard {
			e.GuardStatus, e.GuardReason = c.Status, guardReason(c.Gates)
		}
		out = append(out, e)
	}
	return out, nil
}

// heldRows reads the rows of every instrument named by a held symbol through the range reader.
func heldRows(ctx context.Context, c Config, d time.Time, held map[string]bool) ([]store.Candidate, map[int64]string, error) {
	named, err := c.Range.UnderlyingIDs(ctx, slices.Sorted(maps.Keys(held)))
	if err != nil {
		return nil, nil, fmt.Errorf("option_tracking_page: read underlying ids: %w", err)
	}
	ids := make([]int, len(named))
	symbols := make(map[int64]string, len(named))
	for i, n := range named {
		ids[i], symbols[n.InstrumentID] = int(n.InstrumentID), n.Name
	}
	rows, err := c.Range.CandidatesRange(ctx, dayText(d, eventLookback), dayText(d, 0), eventKinds, ids)
	if err != nil {
		return nil, nil, fmt.Errorf("option_tracking_page: read candidate rows: %w", err)
	}
	return rows, symbols, nil
}

// everyRow reads the rows of each day, newest first, and kind, and the names of their underlyings.
func everyRow(ctx context.Context, c Config, d time.Time, _ map[string]bool) ([]store.Candidate, map[int64]string, error) {
	var rows []store.Candidate
	var ids []int64
	seen := map[int64]bool{}
	for back := 0; back <= eventLookback; back++ {
		day := dayText(d, back)
		for _, kind := range eventKinds {
			got, err := c.Candidates.Candidates(ctx, day, kind)
			if err != nil {
				return nil, nil, fmt.Errorf("option_tracking_page: read %s rows of %s: %w", kind, day, err)
			}
			for _, r := range got {
				rows = append(rows, r)
				if id := int64(r.UnderlyingID); !seen[id] && id != 0 {
					seen[id] = true
					ids = append(ids, id)
				}
			}
		}
	}
	symbols, err := symbolsOf(ctx, c.Names, ids)
	if err != nil {
		return nil, nil, err
	}
	return rows, symbols, nil
}

func heldOf(ctx context.Context, r store.AccountReader, alias string, d time.Time) ([]trackapi.TrackHeld, bool, error) {
	for back := 0; back <= heldLookback; back++ {
		day := dayText(d, back)
		rows, err := r.Positions(ctx, alias, string(day))
		if err != nil {
			return nil, false, fmt.Errorf("option_tracking_page: read positions of %s: %w", day, err)
		}
		if len(rows) == 0 {
			continue
		}
		held := []trackapi.TrackHeld{}
		for _, p := range rows {
			if p.SecType == "option" {
				held = append(held, trackapi.TrackHeld{Underlying: p.Symbol, Expiry: contracts.Day(p.Expiry), Strike: p.Strike,
					Right: side(p.Right), Quantity: p.Quantity})
			}
		}
		return held, true, nil
	}
	return nil, false, nil
}
