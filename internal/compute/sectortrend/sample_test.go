package sectortrend_test

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/blockapi"
	"github.com/andrewrong/optdesk/internal/compute/sectortrendapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// symbols are the sector funds in the order the tests give them.
var symbols = []string{"XLC", "XLK", "SMH", "XLI", "XLRE", "XLE", "XLY", "XLU", "XLF", "XLB", "XLV", "XLP"}

// sample reads testdata/closes.txt, real closes of 2026-10-02 to 2026-12-24, as the input of 12-24.
func sample(t *testing.T) sectortrendapi.Input {
	t.Helper()
	raw, err := os.ReadFile("testdata/closes.txt")
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]*blockapi.CloseIn{}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n")[1:] {
		f := strings.Split(line, "\t")
		s := by[f[0]]
		if s == nil {
			s = &blockapi.CloseIn{Symbol: f[0], Name: f[0]}
			by[f[0]] = s
		}
		s.Days = append(s.Days, contracts.Day(f[1]))
		s.Closes = append(s.Closes, f[2])
	}
	newestFirst := func(symbol string) blockapi.CloseIn {
		s := *by[symbol]
		slices.Reverse(s.Days)
		slices.Reverse(s.Closes)
		return s
	}
	in := sectortrendapi.Input{Day: "2026-12-24", Benchmark: newestFirst("SPY")}
	for _, symbol := range symbols {
		in.Funds = append(in.Funds, newestFirst(symbol))
	}
	return in
}

// without is the series with the close of day removed.
func without(s blockapi.CloseIn, day contracts.Day) blockapi.CloseIn {
	i := slices.Index(s.Days, day)
	if i < 0 {
		return s
	}
	s.Days = slices.Delete(slices.Clone(s.Days), i, i+1)
	s.Closes = slices.Delete(slices.Clone(s.Closes), i, i+1)
	return s
}

func fundOf(t *testing.T, r sectortrendapi.Result, symbol string) sectortrendapi.Fund {
	t.Helper()
	for _, f := range r.Funds {
		if f.Symbol == symbol {
			return f
		}
	}
	t.Fatalf("no fund %s in %+v (left %+v, reason %q)", symbol, r.Funds, r.Left, r.Reason)
	return sectortrendapi.Fund{}
}
