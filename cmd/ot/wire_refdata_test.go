package main

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"sync"
	"testing"

	"github.com/jonboulle/clockwork"
	"google.golang.org/grpc"

	"github.com/andrewrong/optdesk/internal/contracts"
	pb "github.com/andrewrong/optdesk/internal/contracts/genpb"
	"github.com/andrewrong/optdesk/internal/jobs/reconbars"
	"github.com/andrewrong/optdesk/internal/sources"
	"github.com/andrewrong/optdesk/internal/sources/yfinance"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/bar"
	reconstore "github.com/andrewrong/optdesk/internal/store/recon"
)

// fakeRefData is the RefBarsService and RefEarningsService of pyside: AAPL has one bar on the run day and one date.
type fakeRefData struct {
	pb.UnimplementedRefBarsServiceServer
	pb.UnimplementedRefEarningsServiceServer
	mu    sync.Mutex
	bars  []*pb.RefBarsRequest
	earns []*pb.RefEarningsRequest
}

func (s *fakeRefData) RefBars(_ context.Context, r *pb.RefBarsRequest) (*pb.RefBarsResponse, error) {
	s.mu.Lock()
	s.bars = append(s.bars, r)
	s.mu.Unlock()
	resp := &pb.RefBarsResponse{}
	for _, p := range r.GetPairs() {
		resp.Results = append(resp.Results, &pb.RefBarsResult{Symbol: p.GetSymbol(), Currency: p.GetCurrency(),
			Bars: []*pb.RefBar{{SessionDay: r.GetToDay(), Close: "101.0000", Open: "100.0000", High: "102.0000",
				Low: "99.0000", Volume: "1000.0000"}}})
	}
	return resp, nil
}

func (s *fakeRefData) RefEarnings(_ context.Context, r *pb.RefEarningsRequest) (*pb.RefEarningsResponse, error) {
	s.mu.Lock()
	s.earns = append(s.earns, r)
	s.mu.Unlock()
	resp := &pb.RefEarningsResponse{}
	for _, p := range r.GetSymbols() {
		resp.Results = append(resp.Results, &pb.RefEarningsResult{Symbol: p.GetSymbol(), Currency: p.GetCurrency(),
			Dates: []string{"2099-01-15"}})
	}
	return resp, nil
}

func serveRefData(t *testing.T) (string, *fakeRefData) {
	t.Helper()
	sock := filepath.Join(shortTempDir(t), "p.sock")
	lis, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeRefData{}
	srv := grpc.NewServer()
	pb.RegisterRefBarsServiceServer(srv, fake)
	pb.RegisterRefEarningsServiceServer(srv, fake)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	return sock, fake
}

// absentSocket is a socket path nobody listens on: pyside is down.
func absentSocket(t *testing.T) string { return filepath.Join(shortTempDir(t), "absent.sock") }

func isRetryable(err error) bool {
	te, ok := errors.AsType[contracts.TypedError](err)
	return ok && te.Kind() == contracts.Retryable
}

func TestBarSourceRPC(t *testing.T) {
	t.Parallel()
	sock, fake := serveRefData(t)
	src, err := jobFactory{calendarSocket: sock}.barSource("yfinance")
	if err != nil {
		t.Fatal(err)
	}
	res, err := src.DailyBars(t.Context(), sources.BarRequest{
		Pairs: []sources.BarPair{{Symbol: "AAPL", Currency: "USD"}}, From: "2026-11-02", To: "2026-11-06"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Bars) != 1 || res.Bars[0].Close != "101.0000" || res.Bars[0].Day != "2026-11-06" || len(res.Unanswered) != 0 {
		t.Fatalf("result %+v", res)
	}
	if len(fake.bars) != 1 || fake.bars[0].GetFromDay() != "2026-11-02" || fake.bars[0].GetDeadlineSeconds() <= 0 {
		t.Fatalf("asked %v", fake.bars)
	}
}

// memReconWriter keeps the runs written.
type memReconWriter struct {
	mu   sync.Mutex
	runs []reconstore.Run
}

func (w *memReconWriter) InsertRun(_ context.Context, r reconstore.Run) (int64, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.runs = append(w.runs, r)
	return int64(len(w.runs)), nil
}

func (w *memReconWriter) Close() error { return nil }

type fakeResolve struct{ store.InstrumentStore }

func (fakeResolve) ResolveInstrument(_ context.Context, k store.Identifier, _ store.InstrumentSpec, _ []store.Identifier) (int64, error) {
	return 1, nil
}

type fakeOurBars struct{ bar.BarStore }

func (fakeOurBars) PriceBars(context.Context, int64, string, contracts.Day, contracts.Day) ([]contracts.PriceBar, error) {
	return nil, nil
}

// reconRun builds the real recon_bars job over the socket and runs it for 2026-11-06 with the writer.
func reconRun(t *testing.T, socket string, w *memReconWriter) contracts.JobResult {
	t.Helper()
	f := jobFactory{calendarSocket: socket, inst: fakeResolve{}, bars: fakeOurBars{},
		clk: clockwork.NewRealClock()}.withList(oneUSRow())
	jc := &jobCtx{cfg: runOnceConfig{reconDSN: "recon-dsn"}, f: &f, extra: &closerSet{}}
	open := func(context.Context, string) (reconstore.Writer, error) { return w, nil }
	j, err := f.reconBars(t.Context(), jc, open, reconbars.New, marketsOf(jobReconBars)[0])
	if err != nil {
		t.Fatalf("building recon_bars with pyside down or up failed: %v", err)
	}
	return j.Run(t.Context(), "2026-11-06", nil)
}

func TestReconBarsRPC(t *testing.T) {
	t.Parallel()
	sock, fake := serveRefData(t)
	w := &memReconWriter{}
	if res := reconRun(t, sock, w); res.Err != nil {
		t.Fatal(res.Err)
	}
	if len(w.runs) != 1 || w.runs[0].Status == "failed" || w.runs[0].PairsAsked != 1 {
		t.Fatalf("runs %+v", w.runs)
	}
	if len(fake.bars) != 1 || fake.bars[0].GetPairs()[0].GetSymbol() != "AAPL" {
		t.Fatalf("asked %v", fake.bars)
	}
}

func TestEarningsRefreshRPC(t *testing.T) {
	t.Parallel()
	sock, fake := serveRefData(t)
	mem := &memEvents{}
	f := earnFBFactory(mem)
	f.calendarSocket = sock
	j, err := f.earningsRefresh(marketsOf(jobEarningsRefresh)[0])
	if err != nil {
		t.Fatal(err)
	}
	planDay(t, j, "2026-11-09")
	j.Run(t.Context(), "2026-11-09", nil)
	rows := rowsOf(mem, "US")
	if len(rows) != 1 || rows[0].Source != "yfinance" || rows[0].Status != "listed" || len(fake.earns) != 1 {
		t.Fatalf("rows %+v asked %v", rows, fake.earns)
	}
}

func TestEarningsSourceRPC(t *testing.T) {
	t.Parallel()
	sock, fake := serveRefData(t)
	src, err := newEarningsSourceFor(sock, "US", []string{"AAPL", "MSFT"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := src.Fetch(t.Context())
	if err != nil || len(got) != 2 || got[0].Symbol != "AAPL" || got[0].ReportDate != "2099-01-15" {
		t.Fatalf("listings %+v err %v", got, err)
	}
	if len(fake.earns) != 1 || len(fake.earns[0].GetSymbols()) != 2 || fake.earns[0].GetSymbols()[0].GetCurrency() != "USD" {
		t.Fatalf("asked %v", fake.earns)
	}
}

// TestPysideUnreachable: with pyside down, building both jobs still works and the run of each fails retryable.
func TestPysideUnreachable(t *testing.T) {
	t.Parallel()
	sock := absentSocket(t)
	w := &memReconWriter{}
	res := reconRun(t, sock, w)
	if !isRetryable(res.Err) {
		t.Fatalf("recon_bars err %v, want a retryable error", res.Err)
	}
	if len(w.runs) != 1 || w.runs[0].Status != "failed" {
		t.Fatalf("runs %+v, want one failed run", w.runs)
	}
	src, err := newEarningsSourceFor(sock, "US", []string{"AAPL"})
	if err != nil {
		t.Fatalf("building the earnings source failed: %v", err)
	}
	if _, err := src.Fetch(t.Context()); !isRetryable(err) {
		t.Fatalf("earnings err %v, want a retryable error", err)
	}
	f := earnFBFactory(&memEvents{})
	f.calendarSocket = sock
	if _, err := f.earningsRefresh(marketsOf(jobEarningsRefresh)[0]); err != nil {
		t.Fatalf("building earnings_refresh with pyside down failed: %v", err)
	}
}

// newEarningsSourceFor is the yfinance earnings source of market over the pyside socket for symbols; nothing is
// dialed until Fetch.
func newEarningsSourceFor(socket, market string, symbols []string) (sources.EarningsSource, error) {
	return yfinance.NewEarnings(market, newEarningsCall(socket), sources.EarningsConfig{Symbols: symbols})
}
