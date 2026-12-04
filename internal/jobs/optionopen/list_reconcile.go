package optionopen

import (
	"context"
	"fmt"
	"math/big"
	"strings"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/openquote"
)

// maxTermsBatch is the most instrument ids one OptionTerms call takes.
const maxTermsBatch = 500

// reconcile compares a fully listed group with the contract cache. IBKR is authoritative: a contract whose terms
// differ from the stored current version gets a new version.
func (r *listRun) reconcile(ctx context.Context, n *listName, g listGroup, listed []broker.Contract) contracts.TypedError {
	if terr := r.reviseTerms(ctx, n, g, listed); terr != nil {
		return terr
	}
	return r.retire(ctx, n, g, listed)
}

// retire marks the stored contracts of the group that the listing does not show and clears the mark of those it
// shows again. It runs for a fully listed group only: a short or error answer never reaches it.
func (r *listRun) retire(ctx context.Context, n *listName, g listGroup, listed []broker.Contract) contracts.TypedError {
	d := r.j.d
	if d.Retire == nil {
		return nil
	}
	shown := map[string]bool{}
	for _, c := range listed {
		shown[refKey(g.expiry, c.Strike, c.Right, g.class)] = true
	}
	var gone, back []openquote.OptionRef
	for i, ref := range n.refs {
		if ref.Expiry != g.expiry || ref.TradingClass != g.class {
			continue
		}
		switch listed := shown[refKey(ref.Expiry, ref.Strike, ref.Right, ref.TradingClass)]; {
		case !listed && !ref.Retired:
			gone = append(gone, ref)
			n.refs[i].Retired = true
		case listed && ref.Retired:
			back = append(back, ref)
			n.refs[i].Retired = false
		}
	}
	for _, step := range []struct {
		refs    []openquote.OptionRef
		retired bool
	}{{gone, true}, {back, false}} {
		if len(step.refs) == 0 {
			continue
		}
		if err := d.Retire.SetRetired(ctx, step.refs, step.retired); err != nil {
			return asTyped(err, contracts.Retryable)
		}
	}
	if len(gone) > 0 {
		r.log(fmt.Sprintf("info: contracts retired, the listing no longer shows them stage=%s symbol=%s expiry=%s class=%s count=%d",
			r.j.m.ID, n.st.Symbol, g.expiry, g.class, len(gone)))
	}
	return nil
}

// listedTerms is a listed contract and the instrument the cache holds for it.
type listedTerms struct {
	c  broker.Contract
	id int64
}

// reviseTerms gives a new terms version to each listed contract of the cache whose strike or multiplier is not the
// stored one.
func (r *listRun) reviseTerms(ctx context.Context, n *listName, g listGroup, listed []broker.Contract) contracts.TypedError {
	d := r.j.d
	if d.Terms == nil || d.Reviser == nil {
		return nil
	}
	var known []listedTerms
	var ids []int64
	for _, c := range listed {
		if id, ok := n.refID[refKey(g.expiry, c.Strike, c.Right, g.class)]; ok {
			known = append(known, listedTerms{c, id})
			ids = append(ids, id)
		}
	}
	cur := map[int64]store.OptionTerms{}
	for len(ids) > 0 {
		batch := ids[:min(len(ids), maxTermsBatch)]
		ids = ids[len(batch):]
		got, err := d.Terms.OptionTerms(ctx, batch)
		if err != nil {
			return asTyped(err, contracts.Retryable)
		}
		for _, t := range got {
			cur[t.InstrumentID] = t
		}
	}
	for _, k := range known {
		t, ok := cur[k.id]
		if !ok || (sameDecimal(t.Strike, k.c.Strike) && sameDecimal(t.Multiplier, k.c.Multiplier)) {
			continue
		}
		rev := openquote.OptionTermsRevision{InstrumentID: k.id, Strike: k.c.Strike, Multiplier: k.c.Multiplier, Day: r.day,
			Reason: "terms changed by the pre-open listing"}
		changed, err := d.Reviser.ReviseOptionTerms(ctx, rev)
		if err != nil {
			return asTyped(err, contracts.Retryable)
		}
		if changed {
			r.logTermsChange(n, g, k.c, t)
		}
	}
	return nil
}

// logTermsChange writes the one info line of a terms change: the osi, the conid, the old and the new terms.
func (r *listRun) logTermsChange(n *listName, g listGroup, c broker.Contract, old store.OptionTerms) {
	osi, _ := osiOf(broker.Contract{Symbol: n.st.Symbol, Expiry: strings.ReplaceAll(string(g.expiry), "-", ""), Right: c.Right, Strike: c.Strike})
	r.log(fmt.Sprintf("info: option terms changed stage=%s symbol=%s osi=%s conid=%d old_strike=%s old_multiplier=%s new_strike=%s new_multiplier=%s day=%s",
		r.j.m.ID, n.st.Symbol, osi, c.ConID, old.Strike, old.Multiplier, c.Strike, c.Multiplier, r.day))
}

// sameDecimal says whether two decimal texts are the same number; a text that is no number is never the same.
func sameDecimal(a, b string) bool {
	x, ok1 := new(big.Rat).SetString(a)
	y, ok2 := new(big.Rat).SetString(b)
	return ok1 && ok2 && x.Cmp(y) == 0
}
