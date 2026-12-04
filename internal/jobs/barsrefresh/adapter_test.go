package barsrefresh

import (
	"context"
	"sync"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/sources"
)

// rowAdapter answers every request with the rows it is given and records the requests.
type rowAdapter struct {
	name string
	rows []sources.Row
	mu   sync.Mutex
	reqs []sources.SeriesRequest
}

func (a *rowAdapter) Name() string { return a.name }
func (a *rowAdapter) Fetch(_ context.Context, r sources.SeriesRequest) ([]sources.Row, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.reqs = append(a.reqs, r)
	return a.rows, nil
}

func barRow(day string, px string) sources.Row {
	return sources.Row{
		Kind: sources.KindBar, Day: contracts.Day(day), Status: "ok",
		Values: map[string]string{"open": px, "high": px, "low": px, "close": px},
	}
}

func TestIbkrBarsComeFromTheAdapter(t *testing.T) {
	t.Parallel()
	// covers: A1
	h := historyThatFails(t)
	st := &memBars{}
	j, _ := build(t, h, st, entry("cik:0000000001", "AAA", 101))
	a := &rowAdapter{name: "ibkr", rows: []sources.Row{barRow("2026-11-06", "10.0000"), barRow("2026-11-09", "11.0000")}}
	if !WithAdapters(j, a, nil) {
		t.Fatal("WithAdapters refused a job New built")
	}
	res := j.Run(context.Background(), runDay, keysOf("cik:0000000001"))
	if res.Err != nil || res.Returned != 2 {
		t.Fatalf("result %+v", res)
	}
	if len(a.reqs) != 1 || a.reqs[0].Kind != sources.KindBar || a.reqs[0].Key != "cik:0000000001" ||
		a.reqs[0].To != runDay || a.reqs[0].From != "2025-10-06" || a.reqs[0].Basis != "" {
		t.Fatalf("requests %+v", a.reqs)
	}
	rows := st.epoch(1)
	if len(rows) != 2 || rows[0].Close != "10.0000" || string(rows[0].Source) != "ibkr" || rows[0].Basis != "trades" {
		t.Fatalf("rows %+v", rows)
	}
}

func TestYfinanceBarsComeFromTheAdapter(t *testing.T) {
	t.Parallel()
	// covers: A1
	h := historyThatFails(t)
	st := &memBars{}
	src := &fakeBarSource{fn: func(sources.BarRequest) (sources.BarResult, error) {
		t.Error("the bar source was called directly")
		return sources.BarResult{}, nil
	}}
	j, _ := buildFB(t, closed, fakeCal{}, h, st, src, entry("cik:1", "AAA", 101))
	d := barRow("2026-11-09", "11.0000")
	d.Values["adj_close"] = "10.0000"
	a := &rowAdapter{name: "yfinance", rows: []sources.Row{d}}
	if !WithAdapters(j, nil, a) {
		t.Fatal("WithAdapters refused a job New built")
	}
	res := j.Run(context.Background(), runDay, keysOf("cik:1"))
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	if len(a.reqs) != 1 || !a.reqs[0].Adjusted || !a.reqs[0].Actions || a.reqs[0].Key != "cik:1" {
		t.Fatalf("requests %+v", a.reqs)
	}
	got := rowsOf(st, 101, "trades")
	if len(got) != 1 || string(got[0].Source) != "yfinance" || got[0].Close != "11.0000" || len(rowsOf(st, 101, "adjusted_last")) != 1 {
		t.Fatalf("rows %+v", got)
	}
}
