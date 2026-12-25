package ivhistory

import (
	"math/big"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
)

// floorRule is the placeholder IBKR answers for a Japanese stock it has no implied volatility for: a close within
// tolerance of value is no reliable data.
type floorRule struct{ value, tolerance *big.Rat }

// parseFloor reads the two decimals of the manifest.
func parseFloor(value, tolerance string) (floorRule, error) {
	v, ok := new(big.Rat).SetString(value)
	if !ok || v.Sign() <= 0 {
		return floorRule{}, refuse("jp_stock_floor_iv", "must be a positive decimal")
	}
	t, ok := new(big.Rat).SetString(tolerance)
	if !ok || t.Sign() < 0 {
		return floorRule{}, refuse("jp_stock_floor_tolerance", "must be a decimal of zero or more")
	}
	return floorRule{value: v, tolerance: t}, nil
}

// holds reports whether closePx is the placeholder; a close that is no decimal is not.
func (f floorRule) holds(closePx string) bool {
	x, ok := new(big.Rat).SetString(closePx)
	if !ok || f.value == nil {
		return false
	}
	return x.Abs(x.Sub(x, f.value)).Cmp(f.tolerance) <= 0
}

// hasFloor reports whether the placeholder applies to c: a stock (no index) of the Japanese market. A US name or an
// index may truly be near that number.
func hasFloor(c broker.Contract) bool {
	cl, err := instrumentclass.Classify(instrumentclass.Input{Kind: c.SecType, Currency: c.Currency, Exchange: c.Exchange, Symbol: c.Symbol})
	return err == nil && cl.Market == instrumentclass.MarketJP && cl.Kind != instrumentclass.KindIndex
}
