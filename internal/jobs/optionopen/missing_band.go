package optionopen

import (
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/openquote"
)

// bandHole is a strike the open band needs of a stock that has no stored contract: the expiry lists the strike (a
// stored contract of the other side or a stored put of the neighbour is there) but the side the band needs is not stored.
type bandHole struct {
	UnderlyingID int
	Scope        string // contract:nocontract-<symbol>-<expiry>-<right><strike>
}

// bandHoles lists the strikes of the open band at spot that the stored refs of the standard class do not hold as a
// contract: the puts from the band floor to the spot, and the calls from the spot to the band ceiling for a stock
// with a position. The strikes an expiry lists are those stored at it, of either side.
func (c *Core) bandHoles(day time.Time, spot float64, ts []Target, refs []openquote.OptionRef) []bandHole {
	n := c.nameInput(spot, ts)
	sigma, _ := ResolveSigma(n.PriorCloseSigma, n.LastKnownSigma)
	type grid struct{ puts, calls, all map[float64]string }
	grids := map[contracts.Day]*grid{}
	var days []contracts.Day
	for _, r := range refs {
		if r.TradingClass != ts[0].Symbol {
			continue
		}
		g := grids[r.Expiry]
		if g == nil {
			g = &grid{puts: map[float64]string{}, calls: map[float64]string{}, all: map[float64]string{}}
			grids[r.Expiry] = g
			days = append(days, r.Expiry)
		}
		v := strikeValue(r.Strike)
		g.all[v] = r.Strike
		switch r.Right {
		case string(Put):
			g.puts[v] = r.Strike
		case string(Call):
			g.calls[v] = r.Strike
		}
	}
	slices.Sort(days)
	p := c.Params
	var out []bandHole
	for _, d := range days {
		et, err := dayTime(d)
		if err != nil {
			continue
		}
		dte := dteOf(day, et)
		if dte < p.MinDTE || dte > p.MaxDTE {
			continue
		}
		lo, _ := Band(spot, sigma, dte, p.PutK)
		_, hi := Band(spot, sigma, dte, p.CallK)
		g := grids[d]
		vs := make([]float64, 0, len(g.all))
		for v := range g.all {
			vs = append(vs, v)
		}
		sort.Float64s(vs)
		for _, v := range vs {
			if _, has := g.puts[v]; !has && v >= lo-eps && v <= spot+eps {
				out = append(out, c.hole(ts[0], d, Put, g.all[v]))
			}
			if _, has := g.calls[v]; !has && n.HasPosition && v >= spot-eps && v <= hi+eps {
				out = append(out, c.hole(ts[0], d, Call, g.all[v]))
			}
		}
	}
	return out
}

func (c *Core) hole(t Target, d contracts.Day, r Right, strike string) bandHole {
	return bandHole{UnderlyingID: t.Item.UnderlyingID, Scope: fmt.Sprintf("contract:nocontract-%s-%s-%s%s", t.Symbol, d, r, strike)}
}

// addedWithoutQuote is the rows of contracts that are not items of the plan (added by the live band) that got no
// quote: asked and not ok or partial, and not deferred (a contract over the cap of the stock was not asked).
func addedWithoutQuote(items []contracts.OptionOpenItem, rows []contracts.OptionOpen) []contracts.OptionOpen {
	in := make(map[int]bool, len(items))
	for _, it := range items {
		in[it.InstrumentID] = true
	}
	var out []contracts.OptionOpen
	for _, r := range rows {
		if !in[r.InstrumentID] && r.Status != stOK && r.Status != stPartial && r.Status != stDeferred {
			out = append(out, r)
		}
	}
	return out
}

// withBand adds the band misses to the count of a key: each hole and each added row without a quote is an expected
// contract that was not collected.
func (sc keyScope) withBand(holes []bandHole, added []contracts.OptionOpen, osi map[int]string) keyScope {
	for _, h := range holes {
		sc.missing = append(sc.missing, h.Scope)
	}
	for _, r := range added {
		sc.missing = append(sc.missing, missingScope(r.InstrumentID, osi))
	}
	sc.expected += len(holes) + len(added)
	sort.Strings(sc.missing)
	return sc
}

// warnBand writes one WARN line per underlying that has holes or added rows without a quote, with their counts.
func warnBand(log *slog.Logger, holes []bandHole, added []contracts.OptionOpen) {
	if log == nil {
		log = slog.Default()
	}
	noContract, noQuote := map[int]int{}, map[int]int{}
	for _, h := range holes {
		noContract[h.UnderlyingID]++
	}
	for _, r := range added {
		noQuote[r.UnderlyingID]++
	}
	ids := map[int]bool{}
	for id := range noContract {
		ids[id] = true
	}
	for id := range noQuote {
		ids[id] = true
	}
	order := make([]int, 0, len(ids))
	for id := range ids {
		order = append(order, id)
	}
	sort.Ints(order)
	for _, id := range order {
		log.Warn("option_open: band strikes missing", "underlying_id", id, "no_contract", noContract[id], "added_no_quote", noQuote[id])
	}
}
