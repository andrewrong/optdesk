package talibind

import (
	"errors"
	"math"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/contracttest"
	"github.com/andrewrong/optdesk/internal/contracts"
)

var _ compute.NewIndicatorsFunc = New

func TestContract(t *testing.T) {
	t.Parallel()
	contracttest.Indicators(contracttest.Wrap(t), New)
}

func TestWarmupIsNaN(t *testing.T) {
	t.Parallel()
	v := make([]float64, 40)
	for i := range v {
		v[i] = 10 + float64(i%7)
	}
	ind := New()
	checkNaN := func(name string, got []float64, n int) {
		t.Helper()
		if len(got) != len(v) {
			t.Fatalf("%s: length %d, want %d", name, len(got), len(v))
		}
		for i, x := range got {
			if (i < n) != math.IsNaN(x) {
				t.Errorf("%s[%d] = %v, want NaN exactly for the first %d", name, i, x, n)
			}
		}
	}
	for name, f := range map[string]func([]float64, int) ([]float64, error){
		"SMA": ind.SMA, "EMA": ind.EMA, "WMA": ind.WMA,
	} {
		got, err := f(v, 5)
		if err != nil {
			t.Fatal(err)
		}
		checkNaN(name, got, 4)
	}
	for name, f := range map[string]func([]float64, int) ([]float64, error){"RSI": ind.RSI, "ROC": ind.ROC} {
		got, err := f(v, 5)
		if err != nil {
			t.Fatal(err)
		}
		checkNaN(name, got, 5)
	}
	m, s, h, err := ind.MACD(v, 3, 6, 4)
	if err != nil {
		t.Fatal(err)
	}
	checkNaN("macd", m, 8)
	checkNaN("signal", s, 8)
	checkNaN("hist", h, 8)
	u, mid, l, err := ind.BBands(v, 5, 2, 2, compute.MASMA)
	if err != nil {
		t.Fatal(err)
	}
	checkNaN("upper", u, 4)
	checkNaN("middle", mid, 4)
	checkNaN("lower", l, 4)
	a, err := ind.ATR(v, v, v, 5)
	if err != nil {
		t.Fatal(err)
	}
	checkNaN("atr", a, 5)
	short, err := ind.SMA(v[:3], 5)
	if err != nil {
		t.Fatal(err)
	}
	checkNaN2 := func(got []float64) {
		if len(got) != 3 || !math.IsNaN(got[0]) || !math.IsNaN(got[2]) {
			t.Errorf("input shorter than the period: %v, want all NaN", got)
		}
	}
	checkNaN2(short)
}

func TestBadPeriod(t *testing.T) {
	t.Parallel()
	v := []float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
	ind := New()
	permanentErr := func(name string, err error) {
		t.Helper()
		var te contracts.TypedError
		if !errors.As(err, &te) || te.Kind() != contracts.Permanent {
			t.Errorf("%s: err = %v, want Permanent TypedError", name, err)
		}
	}
	for name, f := range map[string]func([]float64, int) ([]float64, error){
		"SMA": ind.SMA, "EMA": ind.EMA, "WMA": ind.WMA, "RSI": ind.RSI, "ROC": ind.ROC,
	} {
		for _, p := range []int{0, -1} {
			got, err := f(v, p)
			permanentErr(name, err)
			if got != nil {
				t.Errorf("%s(%d): result %v with an error", name, p, got)
			}
		}
	}
	_, err := ind.RSI(v, 1)
	permanentErr("RSI 1", err)
	permanentErr("MACD fast 0", errOf4(ind.MACD(v, 0, 5, 3)))
	permanentErr("MACD fast = slow", errOf4(ind.MACD(v, 5, 5, 3)))
	permanentErr("MACD signal 0", errOf4(ind.MACD(v, 3, 5, 0)))
	permanentErr("BBands 0", errOf4(ind.BBands(v, 0, 2, 2, compute.MASMA)))
	permanentErr("BBands maType", errOf4(ind.BBands(v, 3, 2, 2, compute.MAType(99))))
	_, err = ind.ATR(v, v, v, 0)
	permanentErr("ATR 0", err)
	_, err = ind.ATR(v, v[:5], v, 3)
	permanentErr("ATR unequal", err)
	permanentErr("MACD fast 1", errOf4(ind.MACD(v, 1, 5, 3)))
	permanentErr("BBands 1", errOf4(ind.BBands(v, 1, 2, 2, compute.MASMA)))
	permanentErr("BBands 10001", errOf4(ind.BBands(v, 10001, 2, 2, compute.MASMA)))
	permanentErr("BBands NaN dev", errOf4(ind.BBands(v, 3, math.NaN(), 2, compute.MASMA)))
	_, err = ind.SMA(v, 100001)
	permanentErr("SMA 100001", err)
	_, err = ind.SMA(nil, 0)
	permanentErr("SMA empty 0", err)
	_, err = ind.SMA(nil, 100001)
	permanentErr("SMA empty 100001", err)
	permanentErr("BBands empty 1", errOf4(ind.BBands(nil, 1, 2, 2, compute.MASMA)))
	permanentErr("MACD empty fast 1", errOf4(ind.MACD(nil, 1, 5, 3)))
	permanentErr("BBands Inf dev", errOf4(ind.BBands(v, 3, math.Inf(1), 2, compute.MASMA)))
	_, err = ind.SMA(v, math.MinInt32)
	permanentErr("SMA MinInt32", err)
	permanentErr("MACD signal MinInt32", errOf4(ind.MACD(v, 3, 5, math.MinInt32)))
	permanentErr("BBands MinInt32", errOf4(ind.BBands(v, math.MinInt32, 2, 2, compute.MASMA)))
	permanentErr("BBands dev -4e37", errOf4(ind.BBands(v, 3, -4e37, 2, compute.MASMA)))
}

func TestEmptyInput(t *testing.T) {
	t.Parallel()
	ind := New()
	s, err := ind.SMA(nil, 5)
	if err != nil || s == nil || len(s) != 0 {
		t.Errorf("SMA empty: %v %v", s, err)
	}
	m, sg, h, err := ind.MACD(nil, 12, 26, 9)
	if err != nil || len(m) != 0 || len(sg) != 0 || len(h) != 0 {
		t.Errorf("MACD empty: %v %v %v %v", m, sg, h, err)
	}
	u, mid, l, err := ind.BBands(nil, 20, 2, 2, compute.MASMA)
	if err != nil || len(u) != 0 || len(mid) != 0 || len(l) != 0 {
		t.Errorf("BBands empty: %v %v %v %v", u, mid, l, err)
	}
}

func TestShortInputIsAllNaN(t *testing.T) {
	t.Parallel()
	v := []float64{1, 2, 3}
	ind := New()
	r, err := ind.RSI(v, 14)
	if err != nil || len(r) != 3 || !math.IsNaN(r[0]) || !math.IsNaN(r[2]) {
		t.Errorf("RSI short: %v %v", r, err)
	}
	a, err := ind.ATR(v, v, v, 14)
	if err != nil || len(a) != 3 || !math.IsNaN(a[2]) {
		t.Errorf("ATR short: %v %v", a, err)
	}
	ro, err := ind.ROC(v, 14)
	if err != nil || len(ro) != 3 || !math.IsNaN(ro[2]) {
		t.Errorf("ROC short: %v %v", ro, err)
	}
	m, s, h, err := ind.MACD(v, 12, 26, 9)
	if err != nil || len(m) != 3 || len(s) != 3 || len(h) != 3 || !math.IsNaN(m[2]) || !math.IsNaN(s[2]) || !math.IsNaN(h[2]) {
		t.Errorf("MACD short: %v %v %v %v", m, s, h, err)
	}
}

// errOf4 keeps the error of a call that returns three values and an error.
func errOf4[A, B, C any](_ A, _ B, _ C, err error) error { return err }
