package optionopen

import (
	"context"
	"errors"
	"slices"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// The pull by stock (docs/contracts/store/workitem.md): the work ledger keeps one item for each stock of the plan,
// and asks the pull for the stocks that are open. The batches are only how they are fetched.

// StockState is one stock of the plan of a day: its expected contracts and those answered.
type StockState struct {
	Symbol             string
	Expected, Answered int
	// Done says the answered share is reached, or no contract is expected.
	Done bool
	// Waiting says a contract the rule still wants was not asked: the broker was unavailable or the budget spent.
	Waiting bool
}

// Stocks reads the plan of day and the stored rows and says where each stock with an expected contract stands, in
// the order of the pull. It asks the broker nothing and gives none before the plan of the day is stored.
func (p *pull) Stocks(ctx context.Context, day contracts.Day) ([]StockState, error) {
	items, names, err := p.planned(ctx, day)
	if err != nil || len(items) == 0 {
		return nil, err
	}
	ids := make([]int64, len(items))
	for i, it := range items {
		ids[i] = int64(it.InstrumentID)
	}
	stored, err := p.reader.OptionOpenSlot(ctx, day, p.m.Slot, ids)
	if err != nil {
		return nil, newErr(contracts.Retryable, "stored rows: %v", err)
	}
	rows := rowsByID(slices.DeleteFunc(stored, func(r contracts.OptionOpen) bool { return r.Slot != p.m.Slot }))
	var out []StockState
	for _, s := range stockShares(items, rows) {
		if s.expected > 0 {
			out = append(out, p.stateOf(names[int64(s.underlying)], s))
		}
	}
	return out, nil
}

func (p *pull) stateOf(symbol string, s stockShare) StockState {
	return StockState{Symbol: symbol, Expected: s.expected, Answered: s.answered, Done: !s.under(p.m.AnsweredShare)}
}

// planned are the plan items of day, held stocks first, with the symbols of their underlyings; none without a plan.
func (p *pull) planned(ctx context.Context, day contracts.Day) ([]contracts.OptionOpenItem, map[int64]string, error) {
	items, err := p.d.Plans.Plan(ctx, day, p.m.Slot)
	if err != nil {
		return nil, nil, newErr(contracts.Retryable, "plan: %v", err)
	}
	names, err := p.underlyingNames(ctx, items)
	if err != nil {
		return nil, nil, asTyped(err, contracts.Retryable)
	}
	return heldUnderlyingsFirst(items), names, nil
}

// RunStocks pulls the stocks of symbols, in batches as Run does, and says where each stands after it. The result has
// an error only when the pull failed; a stock left under the answered share is told by its state.
func (p *pull) RunStocks(ctx context.Context, day contracts.Day, symbols []string) (contracts.JobResult, []StockState) {
	if _, terr := p.runPlan(ctx, day); terr != nil {
		return contracts.JobResult{Err: terr}, nil
	}
	items, names, err := p.planned(ctx, day)
	if err != nil {
		return contracts.JobResult{Err: asTyped(err, contracts.Retryable)}, nil
	}
	items = slices.DeleteFunc(slices.Clone(items), func(it contracts.OptionOpenItem) bool {
		return !slices.Contains(symbols, names[int64(it.UnderlyingID)])
	})
	var res contracts.JobResult
	var states []StockState
	for _, b := range p.cutBatches(items) {
		rows, osi, holes, terr := p.runKey(ctx, b)
		if terr != nil {
			res.Err = terr
			p.fault(day, []contracts.ExpectedKey{{DatasetID: p.datasetID, SubjectKey: b.subject}}, res)
			return res, states
		}
		added := addedWithoutQuote(b.items, rows)
		warnBand(p.d.Log, holes, added)
		rows, _ = splitAdded(b.items, rows)
		byID := rowsByID(rows)
		if _, err := p.logShares(ctx, b.subject, b.items, byID); err != nil {
			res.Err = asTyped(err, contracts.Retryable)
			return res, states
		}
		for _, s := range stockShares(b.items, byID) {
			of := func(it contracts.OptionOpenItem) bool { return it.UnderlyingID != s.underlying }
			own := slices.DeleteFunc(slices.Clone(b.items), of)
			symbol := names[int64(s.underlying)]
			sc := scopeOf(own, rows, osi).withBand(
				slices.DeleteFunc(slices.Clone(holes), func(h bandHole) bool { return h.UnderlyingID != s.underlying }),
				slices.DeleteFunc(slices.Clone(added), func(r contracts.OptionOpen) bool { return r.UnderlyingID != s.underlying }),
				osi)
			p.settleKey(ctx, day, contracts.ExpectedKey{DatasetID: p.datasetID, SubjectKey: symbol}, sc)
			state := p.stateOf(symbol, s)
			state.Waiting = p.waiting(own, byID)
			states = append(states, state)
			res.Returned += s.expected
			res.Usable += s.answered
		}
	}
	if ctx.Err() != nil && res.Err == nil {
		res.Err = asTyped(errors.Join(errors.New("the run was cut"), context.Cause(ctx)), contracts.Retryable)
	}
	return res, states
}
