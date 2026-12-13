package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/contracts/gen"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/bar"
)

const checkDay = "2026-11-04"

// checkBars is a bar store that holds stored rows and fails the test on any write that reaches it.
type checkBars struct {
	bar.BarStore
	t      *testing.T
	mu     sync.Mutex
	stored []contracts.PriceBar
	writes int
}

func (s *checkBars) PriceBars(_ context.Context, id int64, basis string, from, to contracts.Day) ([]contracts.PriceBar, error) {
	var out []contracts.PriceBar
	for _, r := range s.stored {
		if int64(r.InstrumentID) == id && string(r.Basis) == basis && string(contracts.Day(r.SessionDay.Format("2006-01-02"))) >= string(from) &&
			r.SessionDay.Format("2006-01-02") <= string(to) {
			out = append(out, r)
		}
	}
	return out, nil
}

func (s *checkBars) wrote() { s.mu.Lock(); s.writes++; s.mu.Unlock() }

func (s *checkBars) InsertPriceBars(context.Context, []contracts.PriceBar) (int, error) {
	s.wrote()
	return 0, nil
}

func (s *checkBars) UpsertPriceBars(context.Context, []contracts.PriceBar, string) (bar.BarWriteCount, error) {
	s.wrote()
	return bar.BarWriteCount{}, nil
}

func (s *checkBars) ReplacePriceBars(context.Context, []contracts.PriceBar, string) (bar.BarWriteCount, error) {
	s.wrote()
	return bar.BarWriteCount{}, nil
}

func (s *checkBars) Close() error { return nil }

// checkInst is an instrument store with two stocks bound to con ids 265598 (id 7) and 4391 (id 8).
type checkInst struct{ store.InstrumentStore }

func (checkInst) ResolveInstrument(_ context.Context, k store.Identifier, _ store.InstrumentSpec, _ []store.Identifier) (int64, error) {
	switch k.Value {
	case "265598":
		return 7, nil
	case "4391":
		return 8, nil
	}
	return 0, fmt.Errorf("unknown %s", k.Value)
}

func (checkInst) InstrumentsByConID(_ context.Context, ids []int64) (map[int64]int64, error) {
	all := map[int64]int64{265598: 7, 4391: 8}
	out := map[int64]int64{}
	for _, c := range ids {
		if id, ok := all[c]; ok {
			out[c] = id
		}
	}
	return out, nil
}

func (checkInst) Close() error { return nil }

// checkJob is a bars_refresh stand-in: for every planned key it fetches fixed rows and upserts them through the
// writer it was built over, as the real job does.
type checkJob struct {
	id      string
	rest    bool
	w       bar.PriceBarWriter
	res     store.InstrumentResolver
	fetched []contracts.PriceBar // rows to write, each with the con id key of its instrument in conIDs
	conIDs  []int64
	failure contracts.TypedError
}

func (j *checkJob) ID() string { return j.id }

func (j *checkJob) Plan(context.Context, contracts.Day) ([]contracts.ExpectedKey, string, error) {
	if !j.rest {
		return nil, "", nil
	}
	return []contracts.ExpectedKey{{DatasetID: "obs.price_bar", SubjectKey: "AAPL"}, {DatasetID: "obs.price_bar", SubjectKey: "MSFT"}}, "", nil
}

func (j *checkJob) Run(ctx context.Context, _ contracts.Day, keys []contracts.ExpectedKey) contracts.JobResult {
	if j.failure != nil {
		return contracts.JobResult{Err: j.failure}
	}
	for _, k := range keys {
		if k.SubjectKey != "AAPL" {
			continue
		}
		for _, c := range j.conIDs {
			if _, err := j.res.ResolveInstrument(ctx, store.Identifier{Scheme: "ibkr_conid", Value: strconv.FormatInt(c, 10)}, store.InstrumentSpec{}, nil); err != nil {
				return contracts.JobResult{Err: errTyped{err}}
			}
		}
	}
	if _, err := j.w.(bar.PriceBarUpserter).UpsertPriceBars(ctx, j.fetched, "bars_refresh:"+checkDay); err != nil {
		return contracts.JobResult{Err: errTyped{err}}
	}
	return contracts.JobResult{Returned: len(j.fetched), Usable: len(j.fetched)}
}

func (j *checkJob) Rules() runner.JobRules { return stubRules }

type errTyped struct{ error }

func (errTyped) Kind() contracts.ErrorKind { return contracts.Retryable }

func priceBar(id int, basis, closeText, src string) contracts.PriceBar {
	d, _ := time.Parse("2006-01-02", checkDay)
	return contracts.PriceBar{InstrumentID: id, Basis: gen.PriceBarBasis(basis), SessionDay: types.SerializableDate{Time: d},
		Open: closeText, High: closeText, Low: closeText, Close: closeText, Currency: "USD", Source: gen.PriceBarSource(src), AdjustEpoch: 1}
}

type checkRig struct {
	*rig
	bars    *checkBars
	failure contracts.TypedError
}

// newCheckRig wires bars_refresh to checkJob over a store holding stored; fetched is what the job writes.
func newCheckRig(t *testing.T, stored, fetched []contracts.PriceBar) *checkRig {
	t.Helper()
	r := &checkRig{rig: newRig(t, fullEnv+barEnv), bars: &checkBars{t: t, stored: stored}}
	d := &r.a.deps
	withBarFakes(d)
	d.openBar = func(context.Context, string) (bar.BarStore, error) { return r.bars, nil }
	d.openInstrument = func(context.Context, string) (store.InstrumentStore, error) { return checkInst{}, nil }
	d.newClock = func() clock.Clock { return fakeClock{time.Date(2026, 11, 6, 2, 0, 0, 0, time.UTC)} }
	d.newBarsRefresh = func(_ broker.Broker, _ broker.HistoryClient, res store.InstrumentResolver, w bar.PriceBarWriter,
		_ bar.PriceBarReader, _ []jobs.WatchEntry, _ clock.Clock) (contracts.Job, error) {
		return &checkJob{id: jobBarsRefresh, w: w, res: res, fetched: fetched, conIDs: []int64{265598, 4391}, failure: r.failure}, nil
	}
	d.withBarsMarket = func(j contracts.Job, m shared.Market) (contracts.Job, error) {
		cj := *(j.(*checkJob))
		cj.id, cj.rest = m.ID, m.Rest
		return &cj, nil
	}
	return r
}

func (r *checkRig) check(args ...string) (string, error) {
	var out strings.Builder
	r.a.stdout = &out
	err := commands["sources"](r.a, append([]string{"check"}, args...))
	return out.String(), err
}

// covers: A1
func TestSourcesCheckNoDiff(t *testing.T) {
	t.Parallel()
	stored := []contracts.PriceBar{priceBar(7, "trades", "190.50", "yfinance"), priceBar(8, "trades", "410.00", "yfinance")}
	// 190.504 is inside a price tick (0.01) of the stored 190.50
	fetched := []contracts.PriceBar{priceBar(7, "trades", "190.504", "yfinance"), priceBar(8, "trades", "410.00", "yfinance")}
	r := newCheckRig(t, stored, fetched)
	out, err := r.check("price_bar", checkDay)
	if err != nil {
		t.Fatalf("exit %d: %v\n%s", exitCodeOf(err), err, out)
	}
	if !strings.Contains(out, "no difference") {
		t.Fatalf("output:\n%s", out)
	}
	if r.bars.writes != 0 {
		t.Fatalf("the check wrote to the bar store %d times", r.bars.writes)
	}
}

// covers: A2
func TestSourcesCheckReportsDiff(t *testing.T) {
	t.Parallel()
	stored := []contracts.PriceBar{priceBar(7, "trades", "190.50", "ibkr"), priceBar(7, "adjusted_last", "189.00", "yfinance")}
	fetched := []contracts.PriceBar{priceBar(7, "trades", "191.50", "yfinance"), priceBar(8, "trades", "410.00", "yfinance")}
	r := newCheckRig(t, stored, fetched)
	out, err := r.check("price_bar", checkDay)
	if got := exitCodeOf(err); got != 1 {
		t.Fatalf("exit code %d (%v), want 1\n%s", got, err, out)
	}
	for _, want := range []string{
		"differs instrument=7 basis=trades", "stored open=190.50 high=190.50 low=190.50 close=190.50 volume=- source=ibkr",
		"fetched open=191.50 high=191.50 low=191.50 close=191.50 volume=- source=yfinance",
		"missing instrument=8 basis=trades", "extra instrument=7 basis=adjusted_last",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if r.bars.writes != 0 {
		t.Fatalf("the check wrote to the bar store %d times", r.bars.writes)
	}
}

func TestSourcesCheckFetchFailureExitsTwo(t *testing.T) {
	t.Parallel()
	r := newCheckRig(t, nil, nil)
	r.failure = errTyped{errors.New("yfinance: HTTP 429")}
	out, err := r.check("price_bar", checkDay, "--subject", "AAPL")
	if got := exitCodeOf(err); got != 2 {
		t.Fatalf("exit code %d (%v), want 2\n%s", got, err, out)
	}
	if !strings.Contains(out+err.Error(), "AAPL") || !strings.Contains(out+err.Error(), "yfinance: HTTP 429") {
		t.Fatalf("the failure names neither the key nor the source:\n%s\n%v", out, err)
	}
}

// covers: A4
func TestSourcesCheckUsesProductionRoute(t *testing.T) {
	t.Parallel()
	t.Run("the check reads the source order file the production wiring reads", func(t *testing.T) {
		t.Parallel()
		r := newCheckRig(t, nil, nil)
		writeOrderFile(t, filepath.Join(r.a.getenv("OT_HOME"), "sources.toml"), "[fx_rate\n")
		if _, err := r.check("price_bar", checkDay); !errors.Is(err, errSourceOrder) {
			t.Fatalf("got %v, want the source order refusal", err)
		}
	})
	t.Run("the jobs are the production ones, built over the history client and identifiers of production", func(t *testing.T) {
		t.Parallel()
		var gotRes store.InstrumentResolver
		var gotHist broker.HistoryClient
		r := newCheckRig(t, nil, nil)
		build := r.a.deps.newBarsRefresh
		r.a.deps.newBarsRefresh = func(b broker.Broker, h broker.HistoryClient, res store.InstrumentResolver, w bar.PriceBarWriter,
			rd bar.PriceBarReader, e []jobs.WatchEntry, c clock.Clock) (contracts.Job, error) {
			gotRes, gotHist = res, h
			return build(b, h, res, w, rd, e, c)
		}
		if _, err := r.check("price_bar", checkDay, "--subject", "AAPL"); err != nil {
			t.Fatal(err)
		}
		if gotHist == nil || gotHist == broker.HistoryClient(unreachableHistory{}) {
			t.Fatalf("history client %v is not the one production dials", gotHist)
		}
		known := store.Identifier{Scheme: "ibkr_conid", Value: "265598"}
		if id, err := gotRes.ResolveInstrument(context.Background(), known, store.InstrumentSpec{}, nil); err != nil || id != 7 {
			t.Fatalf("identifier 265598 gave %d, %v, want the stored id 7", id, err)
		}
		if _, err := gotRes.ResolveInstrument(context.Background(), store.Identifier{Scheme: "ibkr_conid", Value: "999"}, store.InstrumentSpec{}, nil); err == nil {
			t.Fatal("an identifier the table does not hold was created instead of refused")
		}
	})
}
