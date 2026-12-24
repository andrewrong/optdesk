package masterchange

import (
	"cmp"
	"maps"
	"math/big"
	"slices"

	"github.com/andrewrong/optdesk/internal/compute/masterchangeapi"
)

// company is one company of two quarters.
type company struct {
	cusips  []string // held in either quarter, ascending
	was, is bool     // held before, held now
	issuer  string
	value   int64 // held now
	// The values before and now of the CUSIPs that no protection rule set aside.
	movedPrev, movedValue int64
	late                  bool // all its holdings of this quarter are late disclosed
	t                     *big.Rat
	reason                masterchangeapi.Reason
}

// companyKey joins the CUSIPs of one issuer: its first six characters. A trust or fund in either quarter keeps the
// full CUSIP, so the key is the same on both sides.
func companyKey(cusip string, prev, cur position) string {
	if isFund(prev.issuer) || isFund(cur.issuer) {
		return cusip
	}
	return cusip[:min(6, len(cusip))]
}

// moved is the share change of a CUSIP at its implied price of this quarter, or of the one before when it is gone.
func moved(prev, cur position) *big.Rat {
	price := ratio(cur.value, cur.shares)
	if cur.shares == 0 {
		price = ratio(prev.value, prev.shares)
	}
	return price.Mul(price, new(big.Rat).SetInt64(cur.shares-prev.shares))
}

// companies joins the CUSIPs of two books into companies, with the value moved in those held on both sides.
func (r rules) companies(prev, cur book) map[string]*company {
	all := map[string]bool{}
	for c := range prev.positions {
		all[c] = true
	}
	for c := range cur.positions {
		all[c] = true
	}
	recoded := r.codeChanges(prev, cur)
	companies := map[string]*company{}
	issuerValue := map[string]int64{} // the value behind the issuer name of a company
	for _, cusip := range slices.Sorted(maps.Keys(all)) {
		p, was := prev.positions[cusip]
		q, is := cur.positions[cusip]
		key := companyKey(cusip, p, q)
		c := companies[key]
		if c == nil {
			c = &company{t: new(big.Rat), late: true}
			companies[key] = c
		}
		c.cusips = append(c.cusips, cusip)
		c.was, c.is = c.was || was, c.is || is
		c.late = c.late && (!is || q.late)
		c.value += q.value
		named := q
		if !is {
			named = p
		}
		// The name of this quarter wins over the one before, then the larger value.
		rank := named.value
		if is {
			rank += prev.v + 1
		}
		if c.issuer == "" || rank > issuerValue[key] {
			c.issuer, issuerValue[key] = named.issuer, rank
		}
		if recoded[cusip] {
			c.reason = masterchangeapi.ReasonCodeChange
			continue
		}
		if r.isSplit(p, q) {
			c.reason = masterchangeapi.ReasonSplit
			continue
		}
		c.t.Add(c.t, moved(p, q))
		c.movedPrev += p.value
		c.movedValue += q.value
	}

	return companies
}

// size turns what was moved into t: the weight of a new or exited company, else the value moved over the larger V.
func (c *company) size(prevV, curV int64) {
	base := max(prevV, curV)
	switch {
	case base == 0:
		c.t.SetInt64(0)
	case !c.was && c.late:
		c.t.SetInt64(0)
		c.reason = masterchangeapi.ReasonLateDisclosed
	case !c.was:
		c.t = ratio(c.movedValue, curV)
	case !c.is:
		c.t = ratio(c.movedPrev, prevV)
		c.t.Neg(c.t)
	default:
		c.t.Quo(c.t, new(big.Rat).SetInt64(base))
	}
}

// changes compares two books and returns the companies, by the size of t, and the activity A.
func (r rules) changes(prev, cur book) ([]masterchangeapi.Change, *big.Rat) {
	companies := r.companies(prev, cur)
	activity := new(big.Rat)
	keys := slices.Sorted(maps.Keys(companies))
	for _, c := range companies {
		c.size(prev.v, cur.v)
		activity.Add(activity, new(big.Rat).Abs(c.t))
	}
	slices.SortStableFunc(keys, func(a, b string) int {
		return cmp.Or(new(big.Rat).Abs(companies[b].t).Cmp(new(big.Rat).Abs(companies[a].t)), cmp.Compare(a, b))
	})
	var out []masterchangeapi.Change
	for _, key := range keys {
		c := companies[key]
		out = append(out, masterchangeapi.Change{Key: key, Issuer: c.issuer, CUSIPs: c.cusips, Action: action(c),
			T: text(c.t), Weight: text(ratio(c.value, cur.v)), Reason: c.reason})
	}
	return out, activity
}

func action(c *company) masterchangeapi.Action {
	switch {
	case !c.was:
		return masterchangeapi.ActionNew
	case !c.is:
		return masterchangeapi.ActionExit
	case c.t.Sign() > 0:
		return masterchangeapi.ActionAdd
	case c.t.Sign() < 0:
		return masterchangeapi.ActionReduce
	}
	return masterchangeapi.ActionUnchanged
}
