package masterchange

import (
	"math/big"
	"slices"
)

// places is the scale of every ratio of a Result.
const places = 6

// text writes r with 6 places, half-even. big.Rat.FloatString rounds half away from zero.
func text(r *big.Rat) string {
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(places), nil)
	num := new(big.Int).Mul(new(big.Int).Abs(r.Num()), scale)
	q, rem := new(big.Int).QuoRem(num, r.Denom(), new(big.Int))
	if c := rem.Lsh(rem, 1).Cmp(r.Denom()); c > 0 || (c == 0 && q.Bit(0) == 1) {
		q.Add(q, big.NewInt(1))
	}
	if r.Sign() < 0 {
		q.Neg(q)
	}
	return new(big.Rat).SetFrac(q, scale).FloatString(places)
}

// ratio is a/b, and 0 when b is 0.
func ratio(a, b int64) *big.Rat {
	if b == 0 {
		return new(big.Rat)
	}
	return big.NewRat(a, b)
}

// median is the middle of the values, the mean of the two middle ones for an even count. values is not empty.
func median(values []*big.Rat) *big.Rat {
	s := slices.Clone(values)
	slices.SortFunc(s, (*big.Rat).Cmp)
	mid := len(s) / 2
	if len(s)%2 == 1 {
		return s[mid]
	}
	sum := new(big.Rat).Add(s[mid-1], s[mid])
	return sum.Quo(sum, big.NewRat(2, 1))
}
