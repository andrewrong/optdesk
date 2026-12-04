package shared

import (
	"context"
	"testing"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/sources"
)

type fixedClock struct{ t time.Time }

func (c fixedClock) Now() time.Time { return c.t }

var testNow = time.Date(2026, 12, 4, 21, 0, 0, 0, time.UTC)

type netSource struct {
	plans []sources.FetchPlan
	pts   []contracts.SeriesPoint
}

func (s *netSource) Fetch(_ context.Context, p sources.FetchPlan) ([]contracts.SeriesPoint, error) {
	s.plans = append(s.plans, p)
	return s.pts, nil
}

type netBars struct {
	reqs []sources.BarRequest
	res  sources.BarResult
}

func (s *netBars) DailyBars(_ context.Context, r sources.BarRequest) (sources.BarResult, error) {
	s.reqs = append(s.reqs, r)
	return s.res, nil
}

type netBroker struct {
	broker.Broker
	resolved int
}

func (b *netBroker) ResolveContract(_ context.Context, c broker.Contract) (broker.Resolved, error) {
	b.resolved++
	c.ConID = 4711
	return broker.Resolved{Listed: true, Contract: c}, nil
}

type netHistory struct {
	broker.HistoryClient
	queries []broker.BarQuery
	bars    []broker.Bar
}

func (h *netHistory) Bars(_ context.Context, q broker.BarQuery) ([]broker.Bar, error) {
	h.queries = append(h.queries, q)
	return h.bars, nil
}

func fredPoint(day string, v float64) contracts.SeriesPoint {
	d, _ := time.Parse("2006-01-02", day)
	return contracts.SeriesPoint{
		SeriesID: "VIXCLS", ObservationDate: types.SerializableDate{Time: d}, Value: &v, Status: "present",
		Unit: "index_points", Source: "fred", SourceRevision: day, PublishedAt: testNow,
	}
}

func rangeFred(t *testing.T) {
	t.Parallel()
	ctx, clk := context.Background(), fixedClock{testNow}
	src := &netSource{pts: []contracts.SeriesPoint{fredPoint("2026-12-01", 16.1), fredPoint("2026-12-02", 16.9), fredPoint("2026-12-03", 17.5)}}
	a := NewFREDAdapter(src, clk)
	rows, err := a.Fetch(ctx, sources.SeriesRequest{Kind: sources.KindSeries, Key: "VIXCLS", From: "2026-11-29", To: "2026-12-03"})
	if err != nil {
		t.Fatal(err)
	}
	if len(src.plans) != 1 || src.plans[0].From != "2026-11-29" || src.plans[0].To != "2026-12-03" ||
		len(src.plans[0].SeriesIDs) != 1 || src.plans[0].SeriesIDs[0] != "VIXCLS" {
		t.Fatalf("plans = %+v", src.plans)
	}
	if len(rows) != 3 || rows[2].Day != "2026-12-03" || rows[2].Values["value"] != "17.5" || rows[2].Source != "fred" ||
		rows[2].Status != "ok" || rows[2].Unit != "index_points" || !rows[2].FetchedAt.Equal(testNow) {
		t.Fatalf("rows = %+v", rows)
	}
}

func rangeYFinance(t *testing.T) {
	t.Parallel()
	ctx, clk := context.Background(), fixedClock{testNow}
	pair := sources.BarPair{Symbol: "AAPL", Currency: "USD"}
	src := &netBars{res: sources.BarResult{Bars: []sources.RefBar{
		{Pair: pair, Day: "2026-12-01", Close: "190.5", Open: "189", High: "191", Low: "188", Volume: "1200"},
		{Pair: pair, Day: "2026-12-02", Close: "191.5"},
		{Pair: pair, Day: "2026-12-03", Close: "192.5"},
	}}}
	ids := IdentifierMap{{sources.KindBar, "AAPL"}: {Symbol: "AAPL", Currency: "USD"}}
	a := NewYFinanceAdapter(src, ids, clk)
	rows, err := a.Fetch(ctx, sources.SeriesRequest{Kind: sources.KindBar, Key: "AAPL", From: "2026-11-29", To: "2026-12-03"})
	if err != nil {
		t.Fatal(err)
	}
	if len(src.reqs) != 1 || src.reqs[0].From != "2026-11-29" || src.reqs[0].To != "2026-12-03" || len(src.reqs[0].Pairs) != 1 || src.reqs[0].Pairs[0] != pair {
		t.Fatalf("reqs = %+v", src.reqs)
	}
	if len(rows) != 3 || rows[0].Values["close"] != "190.5" || rows[0].Values["volume"] != "1200" || rows[0].Values["open"] != "189" ||
		rows[0].Source != "yfinance" || rows[0].Status != "ok" || !rows[0].FetchedAt.Equal(testNow) {
		t.Fatalf("rows = %+v", rows)
	}
}

func rangeIBKRFx(t *testing.T) {
	t.Parallel()
	ctx, clk := context.Background(), fixedClock{testNow}
	b, h := &netBroker{}, &netHistory{bars: []broker.Bar{
		{Day: "2026-12-05", Close: "150.9"}, // after the range end: dropped
		{Day: "2026-12-01", Close: "150.2"}, {Day: "2026-12-02", Close: "150.3"}, {Day: "2026-12-03", Close: "150.4"},
	}}
	ids := IdentifierMap{{sources.KindFX, "USDJPY"}: {SecType: "CASH", Symbol: "USD", Exchange: "IDEALPRO", Currency: "JPY"}}
	a := NewIBKRAdapter(b, h, ids, clk)
	rows, err := a.Fetch(ctx, sources.SeriesRequest{Kind: sources.KindFX, Key: "USDJPY", From: "2026-11-29", To: "2026-12-03"})
	if err != nil {
		t.Fatal(err)
	}
	if len(h.queries) != 1 {
		t.Fatalf("history calls = %d", len(h.queries))
	}
	q := h.queries[0]
	if q.Kind != broker.BarMidpoint || q.DurationDays != 5 || q.End != "2026-12-03" || q.Contract.ConID != 4711 {
		t.Fatalf("query = %+v", q)
	}
	if len(rows) != 3 || rows[0].Day != "2026-12-01" || rows[0].Values["close"] != "150.2" || rows[0].Source != "ibkr" || rows[0].Status != "ok" {
		t.Fatalf("rows = %+v", rows)
	}
}

func rangeIBKRIndex(t *testing.T) {
	t.Parallel()
	ctx, clk := context.Background(), fixedClock{testNow}
	b, h := &netBroker{}, &netHistory{bars: []broker.Bar{{Day: "2026-12-04", Close: "17.9"}}}
	ids := IdentifierMap{{sources.KindSeries, "VIXCLS"}: {SecType: "IND", Symbol: "VIX", Exchange: "CBOE", Currency: "USD", Unit: "index_points"}}
	a := NewIBKRAdapter(b, h, ids, clk)
	rows, err := a.Fetch(ctx, sources.SeriesRequest{Kind: sources.KindSeries, Key: "VIXCLS", From: "2026-12-04", To: "2026-12-04"})
	if err != nil {
		t.Fatal(err)
	}
	q := h.queries[0]
	if len(h.queries) != 1 || q.Kind != broker.BarTrades || q.End != "" || q.DurationDays != 1 {
		t.Fatalf("queries = %+v", h.queries)
	}
	if len(rows) != 1 || rows[0].Values["value"] != "17.9" || rows[0].Unit != "index_points" || rows[0].Key != "VIXCLS" {
		t.Fatalf("rows = %+v", rows)
	}
}

func rangeIBKRUnserved(t *testing.T) {
	t.Parallel()
	ctx, clk := context.Background(), fixedClock{testNow}
	h := &netHistory{}
	a := NewIBKRAdapter(&netBroker{}, h, IdentifierMap{}, clk)
	_, err := a.Fetch(ctx, sources.SeriesRequest{Kind: sources.KindSeries, Key: "VIXCLS", From: "2026-12-04", To: "2026-12-04"})
	if err == nil || len(h.queries) != 0 {
		t.Fatalf("err = %v, queries = %d", err, len(h.queries))
	}
}

func TestAdapterFetchesRangeInOneCall(t *testing.T) {
	t.Parallel()
	// covers: A2
	t.Run("fred", rangeFred)
	t.Run("yfinance", rangeYFinance)
	t.Run("ibkr fx", rangeIBKRFx)
	t.Run("ibkr index series to today", rangeIBKRIndex)
	t.Run("ibkr without identifier is not asked", rangeIBKRUnserved)
}
