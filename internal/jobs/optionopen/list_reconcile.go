package optionopen

import (
	"context"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/openquote"
)

// maxTermsBatch is the most instrument ids one OptionTerms call takes.
const maxTermsBatch = 500

// reconcile compares a fully listed group with the contract cache after the terms were revised (reviseTerms runs
// before the contracts are written, so a shifted ladder is rebound before any osi is asked for again).
func (r *listRun) reconcile(ctx context.Context, n *listName, g listGroup, listed []broker.Contract) contracts.TypedError {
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

// reviseTerms gives a new terms version to each listed contract whose conid is bound to an instrument and whose
// strike, multiplier, right or expiry is not the stored one, whatever the strike band: the band limits only new
// contracts. All changes of the group go to the store in one call, which rebinds the osi identifiers in one
// transaction. Unchanged terms write and log nothing.
func (r *listRun) reviseTerms(ctx context.Context, n *listName, g listGroup, listed []broker.Contract) contracts.TypedError {
	d := r.j.d
	if d.Terms == nil || d.Reviser == nil {
		return nil
	}
	conids := make([]int64, 0, len(listed))
	for _, c := range listed {
		if c.ConID != 0 {
			conids = append(conids, c.ConID)
		}
	}
	ids, err := d.Reviser.InstrumentsByConID(ctx, conids)
	if err != nil {
		return asTyped(err, contracts.Retryable)
	}
	cur, terr := r.currentTerms(ctx, ids)
	if terr != nil {
		return terr
	}
	var revs []openquote.OptionTermsRevision
	old := map[int64]listedTerms{}
	for _, c := range listed {
		id, ok := ids[c.ConID]
		t, has := cur[id]
		if !ok || !has || !termsDiffer(t, c, g.expiry) {
			continue
		}
		rev, terr := r.revision(ctx, n, g, c, id, t)
		if terr != nil {
			return terr
		}
		revs = append(revs, rev)
		old[id] = listedTerms{c: c, old: t}
	}
	if len(revs) == 0 {
		return nil
	}
	changed, err := d.Reviser.ReviseGroupTerms(ctx, revs)
	if err != nil {
		return asTyped(err, contracts.Retryable)
	}
	for _, id := range changed {
		r.logTermsChange(n, g, old[id].c, old[id].old)
		r.termsChanged++
	}
	return nil
}

// listedTerms is a changed contract of the listing with the stored terms it replaces.
type listedTerms struct {
	c   broker.Contract
	old store.OptionTerms
}

// currentTerms reads the current terms of the instruments, in batches.
func (r *listRun) currentTerms(ctx context.Context, ids map[int64]int64) (map[int64]store.OptionTerms, contracts.TypedError) {
	all := make([]int64, 0, len(ids))
	for _, id := range ids {
		all = append(all, id)
	}
	slices.Sort(all)
	cur := map[int64]store.OptionTerms{}
	for len(all) > 0 {
		batch := all[:min(len(all), maxTermsBatch)]
		all = all[len(batch):]
		got, err := r.j.d.Terms.OptionTerms(ctx, batch)
		if err != nil {
			return nil, asTyped(err, contracts.Retryable)
		}
		for _, t := range got {
			cur[t.InstrumentID] = t
		}
	}
	return cur, nil
}

// termsDiffer says whether the listed contract has other terms than the stored current version.
func termsDiffer(t store.OptionTerms, c broker.Contract, expiry contracts.Day) bool {
	return !sameDecimal(t.Strike, c.Strike) || !sameDecimal(t.Multiplier, c.Multiplier) || t.Right != c.Right ||
		(t.ExpirationDate != "" && t.ExpirationDate != expiry)
}

// revision builds the revision of one changed contract. The capture exclusion starts on the session day after the last
// session (master.option_listing) on which the old strike was listed for the conid, never after the day of this run; with
// no history the store falls back to the day the old terms became valid.
func (r *listRun) revision(ctx context.Context, n *listName, g listGroup, c broker.Contract, id int64,
	old store.OptionTerms) (openquote.OptionTermsRevision, contracts.TypedError) {
	osi, _ := osiOf(broker.Contract{Symbol: n.st.Symbol, Expiry: strings.ReplaceAll(string(g.expiry), "-", ""), Right: c.Right, Strike: c.Strike})
	rev := openquote.OptionTermsRevision{InstrumentID: id, Strike: c.Strike, Multiplier: c.Multiplier, Right: c.Right, Expiry: g.expiry,
		OSI: osi, Day: r.day, Reason: "terms changed by the pre-open listing"}
	if r.j.d.Listing == nil {
		return rev, nil
	}
	last, ok, err := r.j.d.Listing.LastListedDay(ctx, c.ConID, old.Strike)
	if err != nil {
		return rev, asTyped(err, contracts.Retryable)
	}
	if !ok {
		return rev, nil
	}
	t, err := dayTime(last)
	if err != nil {
		return rev, nil
	}
	rev.ExclusionFrom = min(contracts.Day(t.AddDate(0, 0, 1).Format(time.DateOnly)), r.day)
	return rev, nil
}

// logTermsChange writes the one WARN line of a terms change; the exclusion start comes from master.option_listing.
func (r *listRun) logTermsChange(n *listName, g listGroup, c broker.Contract, old store.OptionTerms) {
	osi, _ := osiOf(broker.Contract{Symbol: n.st.Symbol, Expiry: strings.ReplaceAll(string(g.expiry), "-", ""), Right: c.Right, Strike: c.Strike})
	r.log(fmt.Sprintf("warn: option terms changed stage=%s symbol=%s osi=%s conid=%d old_strike=%s new_strike=%s right=%s expiry=%s "+
		"old_multiplier=%s new_multiplier=%s class=%s day=%s source=master.option_listing",
		r.j.m.ID, n.st.Symbol, osi, c.ConID, old.Strike, c.Strike, c.Right, g.expiry, old.Multiplier, c.Multiplier, g.class, r.day))
}

// logTermsSummary writes the one line of the run with the number of terms changes; nothing when there is none.
func (r *listRun) logTermsSummary() {
	if r.termsChanged > 0 {
		r.log(fmt.Sprintf("warn: option terms changed summary stage=%s changed=%d day=%s", r.j.m.ID, r.termsChanged, r.day))
	}
}

// sameDecimal says whether two decimal texts are the same number; a text that is no number is never the same.
func sameDecimal(a, b string) bool {
	x, ok1 := new(big.Rat).SetString(a)
	y, ok2 := new(big.Rat).SetString(b)
	return ok1 && ok2 && x.Cmp(y) == 0
}
