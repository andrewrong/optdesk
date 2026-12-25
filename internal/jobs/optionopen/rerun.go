package optionopen

import (
	"context"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/openquote"
)

// keptReasons is what a run that does not pull a stock still owes the reason rows of its key, which each run replaces:
// the names of the contracts, the band holes and the added contracts without a quote.
type keptReasons struct {
	osi   map[int]string
	holes []bandHole
	added []contracts.OptionOpen
}

// keep reads them for the items of the stocks not in ask from the stored chain and rows, and asks nothing: the holes
// are those of the live band at the underlying price the stored rows of the stock carry.
func (p *pull) keep(ctx context.Context, items, ask []contracts.OptionOpenItem, stored map[int]contracts.OptionOpen,
	chain ContractLister) (keptReasons, error) {
	pulled := map[int]bool{}
	for _, it := range ask {
		pulled[it.UnderlyingID] = true
	}
	var rest []contracts.OptionOpenItem
	inPlan := map[int]bool{}
	for _, it := range items {
		inPlan[it.InstrumentID] = true
		if !pulled[it.UnderlyingID] {
			rest = append(rest, it)
		}
	}
	if len(rest) == 0 {
		return keptReasons{}, nil
	}
	ts, err := p.targets(ctx, rest, chain, nil)
	if err != nil {
		return keptReasons{}, err
	}
	k := keptReasons{osi: osiByInstrument(ts)}
	price := map[int]float64{}
	for _, r := range stored {
		if r.UnderlyingPrice != nil {
			price[r.UnderlyingID] = *r.UnderlyingPrice
		}
		if !inPlan[r.InstrumentID] && !pulled[r.UnderlyingID] && !isFinal(r) {
			k.added = append(k.added, r)
		}
	}
	c := &Core{Params: p.params}
	for _, stock := range byStock(ts) {
		spot := price[stock[0].Item.UnderlyingID]
		if spot <= 0 {
			continue
		}
		var refs []openquote.OptionRef
		if refs, err = chain.ListOptions(ctx, int64(stock[0].Item.UnderlyingID)); err != nil {
			return keptReasons{}, err
		}
		k.holes = append(k.holes, c.bandHoles(stock[0].Item.SessionDay.Time, spot, stock, refs)...)
	}
	return k, nil
}

// byStock groups the targets by underlying, in the order of the targets.
func byStock(ts []Target) [][]Target {
	var out [][]Target
	at := map[int]int{}
	for _, t := range ts {
		i, ok := at[t.Item.UnderlyingID]
		if !ok {
			i = len(out)
			at[t.Item.UnderlyingID] = i
			out = append(out, nil)
		}
		out[i] = append(out[i], t)
	}
	return out
}
