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

// liqSessions serves the weekdays of 2026 and January 2027 as XNYS sessions and counts nothing else.
type liqSessions struct{}

func (liqSessions) SessionDays(_ context.Context, _ string, from, to contracts.Day) ([]contracts.SessionDay, error) {
	var out []contracts.SessionDay
	start, _ := time.Parse("2006-01-02", string(from))
	end, _ := time.Parse("2006-01-02", string(to))
	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		if d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
			continue
		}
		out = append(out, contracts.SessionDay{CalendarID: "XNYS", SessionDay: types.SerializableDate{Time: d}, IsSession: true})
	}
	return out, nil
}
func (liqSessions) UpsertSessionDays(context.Context, []contracts.SessionDay) error { return nil }
func (liqSessions) Close() error                                                    { return nil }

// liqStateRows adds the funding series of the tightness state to the rows of the split: every
// weekday from 2026-06-01 to 2026-12-10, SOFR one basis point over IORB.
func liqStateRows() map[string]map[string]float64 {
	rows := liqRows()
	rows["RRPONTSYD"] = map[string]float64{}
	for _, id := range []string{"SOFR", "IORB", "DFF", "DFEDTARU", "RPONTTLD"} {
		rows[id] = map[string]float64{}
	}
	base := map[string]float64{"SOFR": 4.16, "IORB": 4.15, "DFF": 4.13, "DFEDTARU": 4.25, "RPONTTLD": 0}
	for d, _ := time.Parse("2006-01-02", "2026-06-01"); d.Before(time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)); d = d.AddDate(0, 0, 1) {
		if d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
			continue
		}
		day := d.Format("2006-01-02")
		rows["RRPONTSYD"][day] = 130e9
		for id, v := range base {
			rows[id][day] = v
		}
	}
	return rows
}

func TestLiquidityExplainPrintsState(t *testing.T) {
	t.Parallel()
	// covers: A6
	run := commands["liquidity"]
	a, _ := testApp(t, store.DSNEnvPages+"=postgres://h/d\n"+store.DSNEnvRunner+"=postgres://h/r\n")
	var out bytes.Buffer
	a.stdout = &out
	var writes atomic.Int32
	a.deps.openSeries = func(context.Context, string) (store.SeriesStore, error) {
		return liqSeries{rows: liqStateRows(), writes: &writes}, nil
	}
	a.deps.openSessionDay = func(context.Context, string) (store.SessionDayStore, error) { return liqSessions{}, nil }
	if err := run(a, []string{"explain", "2026-12-10"}); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	wants := []string{"liquidity-state-v2", "状态: 正常", "spread_above", "sofr_at_target_upper", "dff_above_iorb", "srf_above",
		"SOFR-IORB", "2026-12-10", "4.25", "未触发"}
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("%q missing:\n%s", want, got)
		}
	}
	if writes.Load() != 0 {
		t.Fatalf("the command wrote %d times", writes.Load())
	}
}
