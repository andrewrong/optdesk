package optionopen

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// The rule of the open pull, US and JP alike: a stock whose answered share of its expected contracts reaches
// answered_share is done; the unanswered contracts of a stock under it are asked extra_rounds times more, and then
// the key ends whatever they answered. An unanswered held contract gets the same extra ask even in a done stock. No
// key-wide ok share is judged.

// answeredRow reports whether the broker answered the contract: a live bid or ask, nobody quotes it, or it does not
// exist. A row with no field and no code, a timeout, a disconnect, an error or one never asked is not answered.
func answeredRow(r contracts.OptionOpen) bool {
	switch r.Status {
	case stOK, stNotListed:
		return true
	case stPartial:
		return r.Bid != nil || r.Ask != nil
	}
	return isNoQuoteRow(r)
}

// expectedItem reports whether the item counts in the expected contracts of its stock: the plan did not defer it and
// the live band did not drop its row.
func expectedItem(it contracts.OptionOpenItem, r contracts.OptionOpen) bool {
	return !it.Deferred && !r.OutsideBand
}

// stockShare is the count of one stock of a key: its expected contracts, those answered and those with both a bid and
// an ask.
type stockShare struct {
	underlying                    int
	expected, answered, bothSides int
}

func (s stockShare) under(share float64) bool {
	return s.expected > 0 && float64(s.answered)/float64(s.expected) < share
}

// stockShares counts the items by stock, in the order of the items. rows holds the rows of the items by instrument
// id; an item with no row is expected and not answered.
func stockShares(items []contracts.OptionOpenItem, rows map[int]contracts.OptionOpen) []stockShare {
	var out []stockShare
	at := map[int]int{}
	for _, it := range items {
		i, ok := at[it.UnderlyingID]
		if !ok {
			i = len(out)
			at[it.UnderlyingID] = i
			out = append(out, stockShare{underlying: it.UnderlyingID})
		}
		r, has := rows[it.InstrumentID]
		if !expectedItem(it, r) {
			continue
		}
		out[i].expected++
		if has && answeredRow(r) {
			out[i].answered++
		}
		if r.Bid != nil && r.Ask != nil {
			out[i].bothSides++
		}
	}
	return out
}

// underStocks is the underlying ids of the stocks under the share.
func underStocks(shares []stockShare, share float64) map[int]bool {
	out := map[int]bool{}
	for _, s := range shares {
		if s.under(share) {
			out[s.underlying] = true
		}
	}
	return out
}

func isHeld(it contracts.OptionOpenItem) bool { return string(it.Class) == string(ClassHeld) }

// heldPending is the unanswered held items a run owes their extra ask although it does not pull their stock: the
// stock is done by its stored rows.
func (p *pull) heldPending(items, ask []contracts.OptionOpenItem, stored map[int]contracts.OptionOpen) []contracts.OptionOpenItem {
	pulled := map[int]bool{}
	for _, it := range ask {
		pulled[it.UnderlyingID] = true
	}
	var out []contracts.OptionOpenItem
	for _, it := range items {
		r := stored[it.InstrumentID] // the zero row of an item with none is expected and not answered
		if isHeld(it) && !pulled[it.UnderlyingID] && expectedItem(it, r) && !answeredRow(r) && p.asks.count(it) <= p.m.ExtraRounds {
			out = append(out, it)
		}
	}
	return out
}

func rowsByID(rows []contracts.OptionOpen) map[int]contracts.OptionOpen {
	out := make(map[int]contracts.OptionOpen, len(rows))
	for _, r := range rows {
		out[r.InstrumentID] = r
	}
	return out
}

// askCounter counts how often each contract of a day was sent to the broker by this job, so that a key the runner
// runs again asks none of them more than 1 + extra_rounds times. A contract never sent (disconnected, not asked) is
// not counted: it waits for the recovery.
type askCounter struct {
	mu sync.Mutex
	n  map[string]int
}

func askKey(day time.Time, id int) string { return fmt.Sprintf("%s|%d", day.Format(time.DateOnly), id) }

func (a *askCounter) count(it contracts.OptionOpenItem) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.n[askKey(it.SessionDay.Time, it.InstrumentID)]
}

func (a *askCounter) sent(rows []contracts.OptionOpen) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, r := range rows {
		if r.SentAt == nil || r.Status == stDisconnected {
			continue
		}
		if a.n == nil {
			a.n = map[string]int{}
		}
		a.n[askKey(r.SessionDay.Time, r.InstrumentID)]++
	}
}

func (a *askCounter) forget(items []contracts.OptionOpenItem) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, it := range items {
		delete(a.n, askKey(it.SessionDay.Time, it.InstrumentID))
	}
}

// stillToAsk drops from the items to ask those of a stock the stored rows already show done, and those the job has
// asked as often as it may.
func (p *pull) stillToAsk(items, ask []contracts.OptionOpenItem, stored map[int]contracts.OptionOpen) []contracts.OptionOpenItem {
	done := map[int]bool{}
	for _, s := range stockShares(items, stored) {
		done[s.underlying] = s.expected > 0 && !s.under(p.m.AnsweredShare)
	}
	var out []contracts.OptionOpenItem
	for _, it := range ask {
		if !done[it.UnderlyingID] && p.asks.count(it) <= p.m.ExtraRounds {
			out = append(out, it)
		}
	}
	return out
}

// againItems is the items an extra round asks: the unanswered held items and those of the stocks under the share, with a row of this
// session that was sent (a disconnected or unasked one waits for the recovery) and asked no more often than allowed.
func (p *pull) againItems(items []contracts.OptionOpenItem, rows map[int]contracts.OptionOpen) []contracts.OptionOpenItem {
	under := underStocks(stockShares(items, rows), p.m.AnsweredShare)
	var out []contracts.OptionOpenItem
	for _, it := range items {
		r, has := rows[it.InstrumentID]
		if !has || !expectedItem(it, r) || answeredRow(r) || r.Status == stDisconnected || r.Status == stDeferred {
			continue
		}
		if (under[it.UnderlyingID] || isHeld(it)) && p.asks.count(it) <= p.m.ExtraRounds {
			out = append(out, it)
		}
	}
	return out
}

// waiting reports whether a contract the rule still wants was not asked (the broker unavailable or the budget spent),
// so that the key is run again while stop_after has not passed.
func (p *pull) waiting(items []contracts.OptionOpenItem, rows map[int]contracts.OptionOpen) bool {
	under := underStocks(stockShares(items, rows), p.m.AnsweredShare)
	for _, it := range items {
		r, has := rows[it.InstrumentID]
		if !has || !expectedItem(it, r) || (!under[it.UnderlyingID] && !isHeld(it)) || p.asks.count(it) > p.m.ExtraRounds {
			continue
		}
		if r.Status == stDisconnected || (r.Status == stDeferred && r.ErrorCode != nil && *r.ErrorCode == codeBudget) {
			return true
		}
	}
	return false
}

// keyShares is the shares of the stocks of a key with their symbols.
type keyShares struct {
	shares []stockShare
	names  map[int]string
}

// shortfall names the stocks under the share with their answered ratio.
func (k keyShares) shortfall(share float64) string {
	var out []string
	for _, s := range k.shares {
		if s.under(share) {
			out = append(out, fmt.Sprintf("%s %d/%d (%.1f%%)", k.names[s.underlying], s.answered, s.expected,
				100*float64(s.answered)/float64(s.expected)))
		}
	}
	return strings.Join(out, ", ")
}

// logShares writes one line per stock of the key.
func (p *pull) logShares(ctx context.Context, subject string, items []contracts.OptionOpenItem, rows map[int]contracts.OptionOpen) (keyShares, error) {
	k := keyShares{shares: stockShares(items, rows), names: map[int]string{}}
	ids := make([]int64, len(k.shares))
	for i, s := range k.shares {
		ids[i] = int64(s.underlying)
	}
	insts, err := p.d.Instruments.Instruments(ctx, ids)
	if err != nil {
		return k, fmt.Errorf("stock names: %w", err)
	}
	for id, spec := range specsOf(insts) {
		k.names[int(id)] = spec.Name
	}
	log := p.d.Log
	if log == nil {
		log = slog.Default()
	}
	for _, s := range k.shares {
		log.Info("option_open stock answered", "key", subject, "symbol", k.names[s.underlying],
			"expected", s.expected, "answered", s.answered, "both_sides", s.bothSides)
	}
	return k, nil
}
