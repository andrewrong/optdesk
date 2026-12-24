package masterchange

import (
	"maps"
	"math/big"
	"slices"
)

// isSplit reports whether the share change of one CUSIP is a split or a reverse split: the share factor, or its
// inverse, is near a whole number, and the value (share factor x price factor) stayed about the same.
func (r rules) isSplit(prev, cur position) bool {
	if prev.shares == 0 || cur.shares == 0 || prev.value == 0 {
		return false
	}
	product := big.NewRat(cur.value, prev.value)
	if product.Cmp(r.splitValueLow) < 0 || product.Cmp(r.splitValueHigh) > 0 {
		return false
	}
	more, fewer := max(prev.shares, cur.shares), min(prev.shares, cur.shares)
	factor := big.NewRat(more, fewer)
	// The two whole numbers around the factor.
	for _, n := range []int64{more / fewer, more/fewer + 1} {
		if n < r.splitMin || n > r.splitMax {
			continue
		}
		gap := new(big.Rat).Sub(factor, big.NewRat(n, 1))
		if gap.Abs(gap).Cmp(new(big.Rat).Mul(r.splitTolerance, big.NewRat(n, 1))) <= 0 {
			return true
		}
	}
	return false
}

// codeChanges are the CUSIPs of the exits and new holdings of one quarter that are one security under a new code:
// the same first six characters or the same name, and about the same market value. Each pairs once, with the
// nearest value.
func (r rules) codeChanges(prev, cur book) map[string]bool {
	paired := map[string]bool{}
	added := slices.Sorted(maps.Keys(cur.positions))
	for _, old := range slices.Sorted(maps.Keys(prev.positions)) {
		if _, held := cur.positions[old]; held {
			continue
		}
		p := prev.positions[old]
		limit := new(big.Rat).Mul(r.codeChangeMaxGap, big.NewRat(p.value, 1))
		best, bestGap := "", int64(0)
		for _, next := range added {
			q := cur.positions[next]
			if _, held := prev.positions[next]; held || paired[next] {
				continue
			}
			if old[:min(6, len(old))] != next[:min(6, len(next))] && sameName(p.issuer) != sameName(q.issuer) {
				continue
			}
			gap := max(q.value-p.value, p.value-q.value)
			if big.NewRat(gap, 1).Cmp(limit) <= 0 && (best == "" || gap < bestGap) {
				best, bestGap = next, gap
			}
		}
		if best != "" {
			paired[old], paired[best] = true, true
		}
	}
	return paired
}
