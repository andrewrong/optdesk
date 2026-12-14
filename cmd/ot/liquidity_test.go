package main

import (
	"bytes"
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/atombender/go-jsonschema/pkg/types"
)

var liqStored = time.Date(2026, 12, 11, 21, 30, 0, 0, time.UTC)

// liqSeries serves two Wednesdays of the split from memory and counts every write.
type liqSeries struct {
	rows   map[string]map[string]float64 // series -> day -> whole USD
	writes *atomic.Int32
}

func (s liqSeries) SeriesPoints(_ context.Context, id string, from, to contracts.Day) ([]contracts.SeriesPoint, error) {
	var out []contracts.SeriesPoint
	for day, v := range s.rows[id] {
		if day < string(from) || day > string(to) {
			continue
		}
		d, _ := time.Parse("2006-01-02", day)
		val := v
		out = append(out, contracts.SeriesPoint{SeriesID: id, ObservationDate: types.SerializableDate{Time: d},
			Value: &val, Status: "present", PublishedAt: liqStored})
	}
	return out, nil
}
func (s liqSeries) InsertSeriesPoints(context.Context, []contracts.SeriesPoint) error {
	s.writes.Add(1)
	return nil
}
func (liqSeries) Close() error { return nil }

func liqRows() map[string]map[string]float64 {
	m := func(prev, cur float64) map[string]float64 {
		return map[string]float64{"2026-12-02": prev * 1e6, "2026-12-09": cur * 1e6}
	}
	return map[string]map[string]float64{
		"WALCL": m(6600000, 6610000), "WRBWFRBL": m(3000000, 2997900), "WDTGAL": m(800000, 830000),
		"WLRRAL": m(500000, 480000), "WLRRAFOIAL": m(340000, 345000), "WLFN": m(2400000, 2402000),
		"RRPONTSYD":      {"2026-12-09": 130e9},
		"TLAACBW027SBOG": {"2026-12-09": 24000e9},
	}
}

func TestLiquidityExplainPrintsInputs(t *testing.T) {
	t.Parallel()
	// covers: A5
	run, ok := commands["liquidity"]
	if !ok {
		t.Fatal("ot liquidity is not registered")
	}
	a, _ := testApp(t, store.DSNEnvPages+"=postgres://h/d\n")
	var out bytes.Buffer
	a.stdout = &out
	var writes atomic.Int32
	a.deps.openSeries = func(context.Context, string) (store.SeriesStore, error) {
		return liqSeries{rows: liqRows(), writes: &writes}, nil
	}
	if err := run(a, []string{"explain", "2026-12-10"}); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, id := range []string{"WALCL", "WRBWFRBL", "WDTGAL", "WLRRAL", "WLRRAFOIAL", "WLFN", "RRPONTSYD", "TLAACBW027SBOG"} {
		if !strings.Contains(got, id) {
			t.Errorf("series %s missing:\n%s", id, got)
		}
	}
	wants := []string{"2026-12-02", "2026-12-09", "6610000000000", "2026-12-11T21:30:00Z", "h41-flow-v1", "放水"}
	wants = append(wants, "WLRRAL-WLRRAFOIAL", "=", "准备金/银行总资产")
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("%q missing:\n%s", want, got)
		}
	}
	if writes.Load() != 0 {
		t.Fatalf("the command wrote %d times", writes.Load())
	}
}
