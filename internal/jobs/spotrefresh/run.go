package spotrefresh

import (
	"context"
	"math"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/store"
)

// target is one symbol of a round: the contract asked and what the row needs of the entry.
type target struct {
	contract broker.Contract
	spec     store.InstrumentSpec
}

// targets are the stocks, ETFs and indices of the entries that instrumentclass places in the market of the job,
// once per symbol. The exchange is the route of the class; an entry's own exchange serves a market the class has no
// route for.
func (j *job) targets(entries []jobs.WatchEntry) []target {
	var out []target
	seen := map[string]bool{}
	for _, e := range entries {
		c := e.Contract
		cl, err := instrumentclass.Classify(instrumentclass.Input{Kind: c.SecType, Currency: c.Currency, Exchange: c.Exchange, Symbol: c.Symbol})
		if err != nil || string(cl.Market) != j.mk.Market || c.Symbol == "" || c.Currency == "" {
			continue
		}
		if cl.Kind != instrumentclass.KindStock && cl.Kind != instrumentclass.KindETF && cl.Kind != instrumentclass.KindIndex {
			continue
		}
		if seen[c.Symbol] {
			continue
		}
		seen[c.Symbol] = true
		c.SecType = cl.SecType
		if cl.Exchange != "" {
			c.Exchange = cl.Exchange
		}
		out = append(out, target{contract: c, spec: store.InstrumentSpec{
			Type: string(cl.Kind), Name: c.Symbol, Currency: c.Currency, CalendarID: j.mk.Calendar,
			Status: "active", PriceIncrement: "0.01", LotSize: "1",
		}})
	}
	return out
}

// Run does one refresh round when a key of keys is the slot of the moment: a slot of the plan of day whose instant has
// come and whose interval has not passed. Any other key asks nothing and writes nothing and answers no_value, so a
// closed market, a holiday, the lunch break and a slot missed by a restart leave the cache as it is. A round that is
// still running makes the slot skipped the same way.
func (j *job) Run(ctx context.Context, day contracts.Day, keys []contracts.ExpectedKey) contracts.JobResult {
	if !j.running.TryLock() {
		return contracts.JobResult{Err: newErr(contracts.NoValue, "the previous round of %s is still running", j.ID())}
	}
	defer j.running.Unlock()
	slots, err := j.slots(ctx, day)
	if err != nil {
		return contracts.JobResult{Err: asTyped(err, contracts.Retryable)}
	}
	now := j.d.Clock.Now()
	for _, k := range keys {
		due, ok := j.KeyDueAt(string(day), k.SubjectKey)
		if !ok {
			return contracts.JobResult{Err: newErr(contracts.Permanent, "bad key %q of day %q", k.SubjectKey, day)}
		}
		if slices.ContainsFunc(slots, due.Equal) && !now.Before(due) && now.Before(due.Add(j.interval())) {
			return j.round(ctx, day)
		}
	}
	return contracts.JobResult{Err: newErr(contracts.NoValue, "no slot of %s is due now on %s", j.ID(), day)}
}

func (j *job) round(ctx context.Context, day contracts.Day) contracts.JobResult {
	d, err := time.Parse(time.DateOnly, string(day))
	if err != nil {
		return contracts.JobResult{Err: newErr(contracts.Permanent, "bad day %q", day)}
	}
	entries, err := j.d.Lister.Entries(ctx)
	if err != nil {
		return contracts.JobResult{Err: asTyped(err, contracts.Retryable)}
	}
	ts := j.targets(entries)
	ids, err := j.resolve(ctx, ts)
	if err != nil {
		return contracts.JobResult{Err: asTyped(err, contracts.Retryable)}
	}
	rctx, cancel := context.WithTimeout(ctx, time.Duration(j.m.RoundSeconds)*time.Second)
	defer cancel()
	rows := j.ask(rctx, ts, ids, d)
	res := contracts.JobResult{Returned: len(ts)}
	if len(rows) == 0 {
		if len(ts) > 0 {
			res.Err = newErr(contracts.NoValue, "no symbol of %s had a last price", j.ID())
		}
		return res
	}
	if err := j.d.Writer.UpsertSpotPrices(ctx, rows); err != nil {
		res.Err = asTyped(err, contracts.Retryable)
		return res
	}
	res.Usable = len(rows)
	return res
}

// resolve gives every target its instrument id; an id once resolved is kept for the next rounds.
func (j *job) resolve(ctx context.Context, ts []target) ([]int64, error) {
	ids := make([]int64, len(ts))
	for i, t := range ts {
		key := t.contract.Symbol + ":" + strconv.FormatInt(t.contract.ConID, 10)
		if id, ok := j.ids[key]; ok {
			ids[i] = id
			continue
		}
		id, err := j.d.Resolver.ResolveInstrument(ctx, store.Identifier{Scheme: "ibkr_conid", Value: strconv.FormatInt(t.contract.ConID, 10)}, t.spec, nil)
		if err != nil {
			return nil, err
		}
		j.ids[key] = id
		ids[i] = id
	}
	return ids, nil
}

// ask takes the Snapshot of the targets in chunks, line_cap / chunk calls at a time, so that no more than line_cap
// lines are held at once, and returns the rows of the symbols that answered a last price. A chunk that fails, or does
// not finish before ctx ends, leaves its symbols out. Nothing is logged per symbol.
func (j *job) ask(ctx context.Context, ts []target, ids []int64, day time.Time) []contracts.SpotPrice {
	workers := max(1, j.m.LineCap/j.m.Chunk)
	sem := make(chan struct{}, workers)
	var (
		mu   sync.Mutex
		rows []contracts.SpotPrice
		wg   sync.WaitGroup
	)
	for from := 0; from < len(ts); from += j.m.Chunk {
		to := min(from+j.m.Chunk, len(ts))
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			wg.Wait()
			return rows
		}
		wg.Add(1)
		go func() {
			defer func() { <-sem; wg.Done() }()
			got := j.snapshot(ctx, ts[from:to], ids[from:to], day)
			mu.Lock()
			rows = append(rows, got...)
			mu.Unlock()
		}()
	}
	wg.Wait()
	return rows
}

func (j *job) snapshot(ctx context.Context, ts []target, ids []int64, day time.Time) []contracts.SpotPrice {
	cs := make([]broker.Contract, len(ts))
	for i, t := range ts {
		cs[i] = t.contract
	}
	qs, err := j.d.Broker.Snapshot(ctx, broker.KindSnapshot, cs)
	if err != nil || len(qs) != len(cs) {
		return nil
	}
	var rows []contracts.SpotPrice
	for i, q := range qs {
		if q.Last == nil || !(*q.Last > 0) || math.IsInf(*q.Last, 0) {
			continue
		}
		recv := q.ReceivedAt
		if recv.IsZero() {
			recv = j.d.Clock.Now()
		}
		r := contracts.SpotPrice{
			InstrumentID: int(ids[i]), Price: *q.Last, Currency: ts[i].contract.Currency,
			ReceivedAt: recv.UTC(), SessionDay: types.SerializableDate{Time: day},
		}
		if q.EventTs != nil {
			e := q.EventTs.UTC()
			r.EventTs = &e
		}
		rows = append(rows, r)
	}
	return rows
}
