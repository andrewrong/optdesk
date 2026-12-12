// Package talibind is compute.Indicators over the official TA-Lib Go module. The adapter is a
// thin one: it checks what TA-Lib does not, calls the library and puts NaN before the first
// defined value.
package talibind

import (
	"fmt"
	"math"

	talib "ta-lib.github.io/go"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// permanent is the TypedError of a bad argument.
type permanent string

func (e permanent) Error() string             { return "talibind: " + string(e) }
func (e permanent) Kind() contracts.ErrorKind { return contracts.Permanent }

// New is a compute.NewIndicatorsFunc. A parameter outside TA-Lib's range (a period below 1;
// below 2 for RSI, BBands and the MACD fast period; above 100000, or 10000 for BBands), a
// MACD whose fast period is not below the slow one, a NaN, infinite or out-of-range BBands
// deviation, an unknown MAType and series of unequal length are Permanent errors. Each result has the input's length, NaN before the first
// defined value.
func New() compute.Indicators { return indicators{core: talib.NewCore()} }

type indicators struct{ core *talib.Core }

var _ compute.Indicators = indicators{}

// rejected is the Permanent error of a call TA-Lib refused; args names the parameters.
func rejected(name, args string, err error) error {
	return permanent(fmt.Sprintf("%s(%s): %v", name, args, err))
}

// place moves the r.NBElement values TA-Lib wrote at the start of out to their bars, which
// end at the last one because every call runs to the last bar, and sets the entries before
// them to NaN.
func place(out []float64, r talib.OutRange) []float64 {
	copy(out[r.BegIdx:], out[:r.NBElement])
	for i := range len(out) - r.NBElement {
		out[i] = math.NaN()
	}
	return out
}

// required refuses a period below 1. TA-Lib would read IntegerDefault (math.MinInt32) as
// "use the default period" and compute instead of refusing it.
func required(name string, periods ...int) error {
	for _, p := range periods {
		if p < 1 {
			return permanent(fmt.Sprintf("%s: period %d below 1", name, p))
		}
	}
	return nil
}

// one runs a TA-Lib function of one output over values once TA-Lib took the period: an
// empty input is checked as a longer one is.
func one(name string, p int, lookback func(int) (int, error), values []float64,
	f func(out []float64) (talib.OutRange, error),
) ([]float64, error) {
	if err := required(name, p); err != nil {
		return nil, err
	}
	if _, err := lookback(p); err != nil {
		return nil, rejected(name, fmt.Sprintf("period %d", p), err)
	}
	out := make([]float64, len(values))
	if len(values) == 0 {
		return out, nil
	}
	r, err := f(out)
	if err != nil {
		return nil, rejected(name, fmt.Sprintf("period %d", p), err)
	}
	return place(out, r), nil
}

func (x indicators) SMA(values []float64, p int) ([]float64, error) {
	return one("SMA", p, x.core.SMALookback, values, func(out []float64) (talib.OutRange, error) {
		return x.core.SMA(0, len(values)-1, values, p, out)
	})
}

func (x indicators) EMA(values []float64, p int) ([]float64, error) {
	return one("EMA", p, x.core.EMALookback, values, func(out []float64) (talib.OutRange, error) {
		return x.core.EMA(0, len(values)-1, values, p, out)
	})
}

func (x indicators) WMA(values []float64, p int) ([]float64, error) {
	return one("WMA", p, x.core.WMALookback, values, func(out []float64) (talib.OutRange, error) {
		return x.core.WMA(0, len(values)-1, values, p, out)
	})
}

func (x indicators) RSI(values []float64, p int) ([]float64, error) {
	return one("RSI", p, x.core.RSILookback, values, func(out []float64) (talib.OutRange, error) {
		return x.core.RSI(0, len(values)-1, values, p, out)
	})
}

func (x indicators) ROC(values []float64, p int) ([]float64, error) {
	return one("ROC", p, x.core.ROCLookback, values, func(out []float64) (talib.OutRange, error) {
		return x.core.ROC(0, len(values)-1, values, p, out)
	})
}

func (x indicators) MACD(values []float64, fast, slow, signal int) (macd, sig, hist []float64, err error) {
	// TA-Lib swaps a fast period above the slow one instead of refusing it.
	if slow <= fast {
		return nil, nil, nil, permanent(fmt.Sprintf("MACD: slow period %d not above fast %d", slow, fast))
	}
	if err := required("MACD fast", fast); err != nil {
		return nil, nil, nil, err
	}
	if err := required("MACD signal", signal); err != nil {
		return nil, nil, nil, err
	}
	if _, err := x.core.MACDLookback(fast, slow, signal); err != nil {
		return nil, nil, nil, rejected("MACD", fmt.Sprintf("fast %d, slow %d, signal %d", fast, slow, signal), err)
	}
	n := len(values)
	macd, sig, hist = make([]float64, n), make([]float64, n), make([]float64, n)
	if n == 0 {
		return macd, sig, hist, nil
	}
	r, err := x.core.MACD(0, n-1, values, fast, slow, signal, macd, sig, hist)
	if err != nil {
		return nil, nil, nil, rejected("MACD", fmt.Sprintf("fast %d, slow %d, signal %d", fast, slow, signal), err)
	}
	return place(macd, r), place(sig, r), place(hist, r), nil
}

func (x indicators) BBands(values []float64, p int, upDev, downDev float64, maType compute.MAType) (upper, middle, lower []float64, err error) {
	var t talib.MAType
	switch maType {
	case compute.MASMA:
		t = talib.MATypeSMA
	case compute.MAEMA:
		t = talib.MATypeEMA
	case compute.MAWMA:
		t = talib.MATypeWMA
	default:
		return nil, nil, nil, permanent(fmt.Sprintf("BBands: unknown MAType %d", maType))
	}
	if err := required("BBands", p); err != nil {
		return nil, nil, nil, err
	}
	// TA-Lib reads RealDefault as "use 2" too.
	if upDev == talib.RealDefault || downDev == talib.RealDefault {
		return nil, nil, nil, permanent("BBands: deviation is TA-Lib's default sentinel")
	}
	if _, err := x.core.BBANDSLookback(p, upDev, downDev, t); err != nil {
		return nil, nil, nil, rejected("BBands", fmt.Sprintf("period %d, deviations %g/%g", p, upDev, downDev), err)
	}
	n := len(values)
	upper, middle, lower = make([]float64, n), make([]float64, n), make([]float64, n)
	if n == 0 {
		return upper, middle, lower, nil
	}
	r, err := x.core.BBANDS(0, n-1, values, p, upDev, downDev, t, upper, middle, lower)
	if err != nil {
		return nil, nil, nil, rejected("BBands", fmt.Sprintf("period %d, deviations %g/%g", p, upDev, downDev), err)
	}
	return place(upper, r), place(middle, r), place(lower, r), nil
}

func (x indicators) ATR(high, low, closes []float64, p int) ([]float64, error) {
	if len(high) != len(low) || len(low) != len(closes) {
		return nil, permanent("ATR: series of unequal length")
	}
	return one("ATR", p, x.core.ATRLookback, closes, func(out []float64) (talib.OutRange, error) {
		return x.core.ATR(0, len(closes)-1, high, low, closes, p, out)
	})
}
