package main

import (
	"context"
	"encoding/json"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/optionopen"
	"github.com/andrewrong/optdesk/internal/store"
)

// Design: R-optdesk-327. After a refresh the candidate rows of the pulled symbols are recomputed with the rule of the
// option_candidates job on the refreshed quotes and the price pulled with them (liveRescoreFunc), kept in the entry of
// the symbol and put over the stored rows by the reader candidates returns. The pages compute nothing.

const (
	// reasonNoLiveQuote is the gate reason of a contract the refresh asked and got no quote for.
	reasonNoLiveQuote = "no_live_quote"
	// reasonNoLiveSpot is the gate reason of every contract of a symbol whose price did not come with the quotes.
	reasonNoLiveSpot = "no_live_spot"
	// reasonRefreshFailed is the gate reason of every contract of a symbol whose refresh failed as a whole.
	reasonRefreshFailed = "refresh_failed"
)

// candidates is the candidate reader of a stock page: the stored rows with the rows the refresh recomputed over them.
// Nil-safe: without live quotes it is the stored reader.
func (l *liveQuotes) candidates(inner store.CandidateReader) store.CandidateReader {
	if l == nil || inner == nil {
		return inner
	}
	return liveCandidates{l: l, inner: inner}
}

type liveCandidates struct {
	l     *liveQuotes
	inner store.CandidateReader
}

// Candidates returns the stored rows of the day; for a symbol the refresh recomputed, its rows are the recomputed ones,
// and for a symbol whose refresh failed they are the stored ones with no advice.
func (c liveCandidates) Candidates(ctx context.Context, day contracts.Day, kind string) ([]store.Candidate, error) {
	rows, err := c.inner.Candidates(ctx, day, kind)
	if err != nil || kind != liveCardKind {
		return rows, err
	}
	c.l.mu.Lock()
	entries := make([]liveEntry, 0, len(c.l.cache))
	for _, e := range c.l.cache {
		if e.day == day && e.under != 0 && (e.failed != "" || e.rescored) {
			entries = append(entries, *e)
		}
	}
	c.l.mu.Unlock()
	if len(entries) == 0 {
		return rows, nil
	}
	for _, e := range entries {
		rows = overlayEntry(rows, e)
	}
	sortByRank(rows)
	return rows, nil
}

// overlayEntry replaces the rows of the underlying of e in rows.
func overlayEntry(rows []store.Candidate, e liveEntry) []store.Candidate {
	var mine, out []store.Candidate
	for _, r := range rows {
		if r.UnderlyingID == e.under {
			mine = append(mine, r)
		} else {
			out = append(out, r)
		}
	}
	if e.failed != "" {
		for _, r := range mine {
			out = append(out, blocked(r, e.failed))
		}
		return out
	}
	have := map[int]bool{}
	for _, r := range e.cands {
		have[r.InstrumentID] = true
		if e.missing[r.InstrumentID] {
			r = blocked(r, reasonNoLiveQuote)
		}
		out = append(out, r)
	}
	for _, r := range mine {
		if e.missing[r.InstrumentID] && !have[r.InstrumentID] {
			out = append(out, blocked(r, reasonNoLiveQuote))
		}
	}
	return out
}

// sortByRank puts the ranked rows first in ascending rank, the rest after them in the order they came.
func sortByRank(rows []store.Candidate) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i].Rank, rows[j].Rank
		if a == nil || b == nil {
			return a != nil && b == nil
		}
		return *a < *b
	})
}

type gateText struct {
	Gate   string `json:"gate"`
	Status string `json:"status"`
	Reason string `json:"reason"`
}

// blocked is r with a blocking quote gate of the reason in front, no rank and the status blocked.
func blocked(r store.Candidate, reason string) store.Candidate {
	gates := []gateText{{Gate: "quote", Status: "block", Reason: reason}}
	var old []gateText
	if json.Unmarshal([]byte(r.Gates), &old) == nil {
		gates = append(gates, old...)
	}
	b, _ := json.Marshal(gates)
	r.Gates, r.Status, r.Rank, r.RankInUnderlying = string(b), "blocked", nil, nil
	return r
}

// marketOfCurrency is the market whose contracts are in currency.
func (l *liveQuotes) marketOfCurrency(currency string) (liveMarket, bool) {
	for _, m := range l.markets {
		if m.currency == currency {
			return m, true
		}
	}
	return liveMarket{}, false
}

// storedCands is the stored candidate reader of market m; nil when the site has none.
func (l *liveQuotes) storedCands(m liveMarket) store.CandidateReader {
	if m.name == "JP" {
		return l.d.CandsJP
	}
	return l.d.Cands
}

// symbolTargets are the targets of one symbol of a call.
type symbolTargets struct {
	under    int
	currency string
	ids      []int
}

func groupTargets(targets []optionopen.Target) map[string]*symbolTargets {
	out := map[string]*symbolTargets{}
	for _, t := range targets {
		s := strings.ToUpper(t.Symbol)
		g := out[s]
		if g == nil {
			g = &symbolTargets{under: t.Item.UnderlyingID, currency: t.Currency}
			out[s] = g
		}
		g.ids = append(g.ids, t.Item.InstrumentID)
	}
	return out
}

// update runs f on the entry of sym under the lock.
func (l *liveQuotes) update(sym string, f func(e *liveEntry)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.cache[sym]
	if e == nil {
		e = &liveEntry{rows: map[int]contracts.OptionOpen{}}
		l.cache[sym] = e
	}
	f(e)
}

// stampSpots puts the price pulled with the quotes on the rows of this call, so that the recompute reads the quote and
// the price of one moment. A symbol whose price did not come leaves its rows without one.
func (l *liveQuotes) stampSpots(targets []optionopen.Target, rows []contracts.OptionOpen) {
	sym := map[int]string{}
	for _, t := range targets {
		sym[t.Item.InstrumentID] = strings.ToUpper(t.Symbol)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, r := range rows {
		e := l.cache[sym[r.InstrumentID]]
		if e == nil || e.spot == "" {
			continue
		}
		p, err := strconv.ParseFloat(e.spot, 64)
		if err != nil {
			continue
		}
		at := e.spotAt
		row := e.rows[r.InstrumentID]
		row.UnderlyingPrice, row.UnderlyingEventTs = &p, &at
		e.rows[r.InstrumentID] = row
	}
}

// rescore recomputes the candidate rows of each symbol of ask the call pulled, at the instant the refresh finished.
func (l *liveQuotes) rescore(ctx context.Context, targets []optionopen.Target, ask []string, got []contracts.OptionOpen, at time.Time) {
	if l.d.Rescore == nil {
		return
	}
	gotIDs := map[int]bool{}
	for _, r := range got {
		gotIDs[r.InstrumentID] = true
	}
	for sym, g := range groupTargets(targets) {
		if !slices.Contains(ask, sym) {
			continue
		}
		m, ok := l.marketOfCurrency(g.currency)
		rd := l.storedCands(m)
		if !ok || rd == nil {
			continue
		}
		l.rescoreSymbol(ctx, sym, g, gotIDs, m, rd, at)
	}
}

func (l *liveQuotes) rescoreSymbol(ctx context.Context, sym string, g *symbolTargets, gotIDs map[int]bool, m liveMarket,
	rd store.CandidateReader, at time.Time) {
	day := m.dayOf(at)
	fail := func(reason string) {
		l.update(sym, func(e *liveEntry) { e.under, e.day, e.failed, e.rescored, e.cands = g.under, day, reason, false, nil })
	}
	l.mu.Lock()
	hasSpot := l.cache[sym] != nil && l.cache[sym].spot != ""
	l.mu.Unlock()
	if !hasSpot {
		fail(reasonNoLiveSpot)
		return
	}
	stored, err := rd.Candidates(ctx, day, liveCardKind)
	if err != nil {
		l.log().Error("live quotes: reading the stored candidates failed", "symbol", sym, "day", day, "err", err)
		fail(reasonRefreshFailed)
		return
	}
	rows, err := l.d.Rescore(ctx, liveRescoreIn{Market: m, Day: day, Symbol: sym, UnderlyingID: g.under, At: at, Stored: stored, Open: l})
	if err != nil {
		l.log().Error("live quotes: the candidate recompute failed", "symbol", sym, "day", day, "err", err)
		fail(reasonRefreshFailed)
		return
	}
	missing := map[int]bool{}
	for _, id := range g.ids {
		if !gotIDs[id] {
			missing[id] = true
		}
	}
	var mine []store.Candidate
	for _, r := range rows {
		if r.UnderlyingID == g.under && r.Kind == liveCardKind {
			mine = append(mine, r)
		}
	}
	// a stored contract the call did not ask (the cap) has no new quote either
	for _, r := range append(slices.Clone(stored), mine...) {
		if r.UnderlyingID == g.under && r.Kind == liveCardKind && !gotIDs[r.InstrumentID] {
			missing[r.InstrumentID] = true
		}
	}
	l.update(sym, func(e *liveEntry) {
		e.under, e.day, e.failed, e.rescored, e.cands, e.missing = g.under, day, "", true, mine, missing
	})
}

// markFailed records that the whole refresh of the symbols of ask failed: their stored rows stay and give no advice.
func (l *liveQuotes) markFailed(targets []optionopen.Target, ask []string, now time.Time) {
	for sym, g := range groupTargets(targets) {
		m, ok := l.marketOfCurrency(g.currency)
		if !ok || !slices.Contains(ask, sym) {
			continue
		}
		day := m.dayOf(now)
		l.update(sym, func(e *liveEntry) {
			e.under, e.day, e.failed, e.rescored, e.cands = g.under, day, reasonRefreshFailed, false, nil
		})
	}
}
