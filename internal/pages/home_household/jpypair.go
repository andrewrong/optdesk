package home_household

import "github.com/andrewrong/optdesk/internal/fxpairs"

// jpyPair is the configured pair that converts yen to USD; empty when the
// list has none, which the rate lookup reads as no rate (a gap).
func jpyPair() string {
	p, _ := fxpairs.PairFor(currencyJPY)
	return p
}
