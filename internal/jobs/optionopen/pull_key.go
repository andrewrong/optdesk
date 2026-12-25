package optionopen

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// runKey quotes the items of one batch that have no final stored row and whose stock is not done, then asks the
// extra rounds; Core writes the rows as they are built. The stored rows of the items not asked are returned with the
// new ones, so the shares count the whole batch. It also returns the osi of each contract it built, by instrument id.
func (p *pull) runKey(ctx context.Context, b batch) ([]contracts.OptionOpen, map[int]string, []bandHole, contracts.TypedError) {
	started := p.d.Clock.Now()
	chain := newChainCache(p.d.Contracts)
	final, ask, stored, err := p.resume(ctx, b.items, chain)
	if err != nil {
		return nil, nil, nil, asTyped(err, contracts.Retryable)
	}
	var pending []contracts.OptionOpenItem
	if b.fresh {
		final, ask = nil, b.items
		p.asks.forget(b.items) // a re-capture is a new pull
	} else {
		all := ask
		ask = p.stillToAsk(b.items, ask, stored)
		final = append(final, storedOf(all, ask, stored)...)
		pending = p.heldPending(b.items, ask, stored)
	}
	kept, err := p.keep(ctx, b.items, ask, stored, chain)
	if err != nil {
		return nil, nil, nil, asTyped(err, contracts.Retryable)
	}
	if len(ask) == 0 && len(pending) == 0 {
		return append(final, kept.added...), kept.osi, kept.holes, nil
	}
	var fill *conidFiller
	var gap *gapRelister
	if p.fill {
		fill = newConidFiller(p.d.Broker, p.d.Resolver, p.d.Options)
		gap = newGapRelister(fill, p.d.Pause, p.d.Log)
	}
	ts, err := p.targets(ctx, slices.Concat(ask, pending), chain, fill)
	if err != nil {
		return nil, nil, nil, asTyped(err, contracts.Retryable)
	}
	if p.adjust != nil {
		p.adjust(ts)
	}
	osi := osiByInstrument(ts)
	maps.Copy(osi, kept.osi)
	ts, held := ts[:len(ask)], ts[len(ask):] // one target for each item, in order
	done, storedAdded := finalIDs(b.items, final)
	c := &Core{
		B: p.d.Broker, Clk: p.d.Clock, Params: p.params, Slot: p.m.Slot, Chunk: p.m.Chunk,
		Budget: time.Duration(p.m.BudgetMinutes) * time.Minute, Beat: time.Duration(p.m.HeartbeatSeconds) * time.Second,
		Log: p.d.Log, Flush: p.history(b).writeMarked(p.d.Writer.InsertOptionOpen),
		Contracts: chain, Instruments: p.d.Instruments, Fill: fill, Gap: gap, Done: done, StoredAdded: storedAdded,
	}
	start := p.d.Clock.Now()
	r := c.Pull(ctx, ts)
	p.asks.sent(r.Rows)
	c.logger().Info(r.Summary.String(), "key", b.subject)
	logKeyTiming(c.logger(), b.subject, p.d.Clock.Now().Sub(started), r)
	rows := slices.Concat(final, r.Rows, kept.added)
	if r.Err != nil {
		return nil, osi, nil, asTyped(r.Err, contracts.Retryable)
	}
	held, first := sendable(held, stored)
	if len(held) > 0 && p.beforeStop(b) {
		if rows, err = p.askAgain(ctx, c, start, held, rows); err != nil {
			return nil, osi, nil, asTyped(err, contracts.Retryable)
		}
	}
	// A held contract with no stored row has just had its first ask: it is owed the extra one like any other.
	rows, err = p.extraRounds(ctx, c, start, b, slices.Concat(ts, first), rows)
	if err != nil {
		return nil, osi, nil, asTyped(err, contracts.Retryable)
	}
	holes := slices.Concat(r.Holes, kept.holes)
	if ctx.Err() != nil {
		return rows, osi, holes, newErr(contracts.Retryable, "the run was cut: %v", context.Cause(ctx))
	}
	return rows, osi, holes, nil
}

// sendable is the targets whose contract could be built, and of them those with no stored row.
func sendable(ts []Target, stored map[int]contracts.OptionOpen) (all, first []Target) {
	for _, t := range ts {
		if t.Problem != "" {
			continue
		}
		all = append(all, t)
		if _, ok := stored[t.Item.InstrumentID]; !ok {
			first = append(first, t)
		}
	}
	return all, first
}

// beforeStop reports whether the clock has not passed stop_after of the day of the batch.
func (p *pull) beforeStop(b batch) bool {
	until, ok := p.LiveUntil(b.items[0].SessionDay.Format(time.DateOnly), "")
	return !ok || p.d.Clock.Now().Before(until)
}

// extraRounds asks the unanswered contracts of the stocks under the share and the unanswered held ones again, at most
// extra_rounds times and not after stop_after; each answer replaces the row in rows.
func (p *pull) extraRounds(ctx context.Context, c *Core, start time.Time, b batch, ts []Target,
	rows []contracts.OptionOpen) ([]contracts.OptionOpen, error) {
	for range p.m.ExtraRounds {
		if ctx.Err() != nil || !p.beforeStop(b) {
			break
		}
		want := map[int]bool{}
		for _, it := range p.againItems(b.items, rowsByID(rows)) {
			want[it.InstrumentID] = true
		}
		var again []Target
		for _, t := range ts {
			if t.Problem == "" && want[t.Item.InstrumentID] {
				again = append(again, t)
			}
		}
		if len(again) == 0 {
			break
		}
		var err error
		if rows, err = p.askAgain(ctx, c, start, again, rows); err != nil {
			return nil, err
		}
	}
	return rows, nil
}

// askAgain asks the targets once more and returns rows with each new row in the place of the old one, or added when
// there was none.
func (p *pull) askAgain(ctx context.Context, c *Core, start time.Time, ts []Target,
	rows []contracts.OptionOpen) ([]contracts.OptionOpen, error) {
	r := c.again(ctx, start, ts, rowsByID(rows))
	p.asks.sent(r.Rows)
	if r.Err != nil {
		return nil, r.Err
	}
	fresh := rowsByID(r.Rows)
	for i, row := range rows {
		if next, ok := fresh[row.InstrumentID]; ok {
			rows[i] = next
			delete(fresh, row.InstrumentID)
		}
	}
	for _, row := range r.Rows {
		if _, ok := fresh[row.InstrumentID]; ok {
			rows = append(rows, row)
		}
	}
	return rows, nil
}

// storedOf is the stored rows of the items of all that are not in ask.
func storedOf(all, ask []contracts.OptionOpenItem, stored map[int]contracts.OptionOpen) []contracts.OptionOpen {
	asked := map[int]bool{}
	for _, it := range ask {
		asked[it.InstrumentID] = true
	}
	var out []contracts.OptionOpen
	for _, it := range all {
		if r, ok := stored[it.InstrumentID]; ok && !asked[it.InstrumentID] {
			out = append(out, r)
		}
	}
	return out
}

// history is the quote history the rows of the batch are judged by.
func (p *pull) history(b batch) quoteHistory {
	ids := make([]int64, len(b.items))
	for i, it := range b.items {
		ids[i] = int64(it.InstrumentID)
	}
	return quoteHistory{reader: p.reader, slot: p.m.Slot, days: p.m.HistoryDays, ids: ids}
}
