package optionopen

import (
	"context"
	"errors"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
)

// The batch request of the evening resolve (docs/design/option-open-limits.md, owner decision 2026-12-05): the
// contracts of one expiry, class and side are asked with the strike left empty, one request at a time. Only the
// contracts of the band that the answer lacks go on to the single ResolveContract request.

// batchGroup is one (expiry, class, side) of the contracts still to resolve.
type batchGroup struct {
	expiry contracts.Day
	right  string
	class  string
	cands  []candidate
}

func (g batchGroup) id() string { return string(g.expiry) + "|" + g.right + "|" + g.class }

// batchGroups groups the candidates the cache and the marks do not hold, in the order of their first candidate.
func batchGroups(cands []candidate, cached, marked map[string]bool) []batchGroup {
	var out []batchGroup
	at := map[string]int{}
	for _, c := range cands {
		if cached[c.key()] || marked[c.key()] {
			continue
		}
		g := batchGroup{expiry: c.expiry, right: c.req.Right, class: c.req.TradingClass}
		i, ok := at[g.id()]
		if !ok {
			i = len(out)
			at[g.id()] = i
			out = append(out, g)
		}
		out[i].cands = append(out[i].cands, c)
	}
	return out
}

// batchResolve asks one request per group and stores the contracts of the band that the answers hold. It returns
// the keys it stored, which the single requests then skip. A failed request leaves its group to the single
// requests; a service that does not list contracts ends the batch for the run.
func (r *keyRun) batchResolve(ctx context.Context, id int64, cands []candidate, cached, marked map[string]bool) (map[string]bool, contracts.TypedError) {
	j := r.j
	lister, ok := j.d.Broker.(broker.ContractLister)
	done := map[string]bool{}
	if !ok {
		return done, nil
	}
	under := broker.Contract{SecType: secOf(instrumentclass.KindStock), Symbol: r.st.Symbol, Exchange: r.st.Exchange, Currency: r.st.Currency, ConID: r.st.ConID}
	budget := time.Duration(j.m.BudgetMinutes) * time.Minute
	for _, g := range batchGroups(cands, cached, marked) {
		if j.d.Clock.Now().Sub(r.start) >= budget || ctx.Err() != nil {
			break
		}
		list, err := lister.ListContracts(ctx, under, g.expiry, g.right, g.class)
		if err != nil {
			j.logf("batch resolve failed stage=%s key=%s expiry=%s class=%s right=%s err=%v", j.m.ID, r.st.Symbol, g.expiry, g.class, g.right, err)
			if errors.Is(err, broker.ErrNotServed) {
				break
			}
			continue
		}
		answered := map[string]broker.Contract{}
		for _, c := range list {
			answered[refKey(g.expiry, c.Strike, g.right, g.class)] = c
		}
		for _, c := range g.cands {
			got, ok := answered[c.key()]
			if !ok || got.ConID <= 0 {
				continue
			}
			if !j.take(r.day) {
				r.cnt.deferred++
				done[c.key()] = true
				continue
			}
			if perr := r.store(ctx, id, c, got); perr != nil {
				var ref *refusedErr
				if !errors.As(perr, &ref) {
					return done, perr
				}
				r.cnt.refused++
				j.logf("contract skipped, instrument refused stage=%s key=%s osi=%s err=%s", j.m.ID, r.st.Symbol, ref.osi, ref.Error())
			} else {
				r.cnt.found++
			}
			done[c.key()] = true
		}
	}
	return done, nil
}

// ListContracts lets the JP wrapper pass the batch request through, with an index asked as the index it is.
func (b jpBroker) ListContracts(ctx context.Context, u broker.Contract, expiry contracts.Day, right, class string) ([]broker.Contract, error) {
	l, ok := b.Broker.(broker.ContractLister)
	if !ok {
		return nil, broker.ErrNotServed
	}
	if b.r.isIndex(u.Symbol) {
		u.SecType, u.Exchange = secOf(instrumentclass.KindIndex), b.r.Chain.Exchange
	}
	return l.ListContracts(ctx, u, expiry, right, class)
}
