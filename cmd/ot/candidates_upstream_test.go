package main

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/optioncandidates"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/candidatecur"
	"github.com/andrewrong/optdesk/internal/store/dividend"
	"github.com/andrewrong/optdesk/internal/store/underlying"
)

// The one watched name of the chain store: AAPL, underlying instrument 7. Its option_eod chain (the previous
// session) holds put 8001; the option_open pull of the day captures put 9001. Both expire inside the DTE window.
const (
	chainUnderlying = int64(7)
	eodPutID        = 8001
	openPutID       = 9001
)

func serialDay(d contracts.Day) types.SerializableDate {
	t, _ := time.Parse(time.DateOnly, string(d))
	return types.SerializableDate{Time: t}
}

// chainStore is the in-memory store set the option_candidates job reads and writes: the eod chain of the previous
// session, the option_open rows the pull has stored so far, the terms, the names, the session days and the
// candidate rows written by each run.
type chainStore struct {
	eodDay contracts.Day // the session day of the stored eod chain
	days   []contracts.Day

	mu       sync.Mutex
	open     []contracts.OptionOpen
	inserted [][]store.Candidate // one entry per InsertCandidates call
}

func newChainStore(eodDay contracts.Day, sessions ...contracts.Day) *chainStore {
	return &chainStore{eodDay: eodDay, days: sessions}
}

// storeOpen adds the open quote of put 9001 for day, as a stored option_open key leaves it.
func (s *chainStore) storeOpen(day contracts.Day) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.open {
		if r.SessionDay.Format(time.DateOnly) == string(day) {
			return
		}
	}
	s.open = append(s.open, contracts.OptionOpen{
		UnderlyingID: int(chainUnderlying), InstrumentID: openPutID, Currency: "USD", Status: 1,
		Bid: new(float64(2.1)), Ask: new(float64(2.2)), BidSize: new(float64(5)), Delta: new(float64(-0.2)),
		UnderlyingPrice: new(float64(101)), MarketDataType: 1, CaptureID: "open-1", SessionDay: serialDay(day),
	})
}

func (s *chainStore) OptionOpen(_ context.Context, day contracts.Day) ([]contracts.OptionOpen, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []contracts.OptionOpen
	for _, r := range s.open {
		if r.SessionDay.Format(time.DateOnly) == string(day) {
			out = append(out, r)
		}
	}
	return out, nil
}

func (s *chainStore) OptionEod(_ context.Context, id int64, from, to contracts.Day) ([]contracts.OptionEod, error) {
	if id != chainUnderlying || s.eodDay < from || s.eodDay > to {
		return nil, nil
	}
	return []contracts.OptionEod{{
		UnderlyingID: int(chainUnderlying), InstrumentID: eodPutID, SessionDay: serialDay(s.eodDay),
		Bid: new(float64(1.9)), Ask: new(float64(2.0)), BidSize: new(float64(5)), OpenInterest: new(float64(50)),
		UnderlyingPrice: new(float64(99)), Status: 1, MarketDataType: 1, CaptureID: "eod-1",
	}}, nil
}

func (s *chainStore) OptionEodLatest(context.Context, contracts.Day) ([]store.OptionEodLatest, error) {
	return []store.OptionEodLatest{{UnderlyingID: chainUnderlying, SessionDay: s.eodDay}}, nil
}

func (s *chainStore) OptionTerms(_ context.Context, ids []int64) ([]store.OptionTerms, error) {
	var out []store.OptionTerms
	for _, id := range ids {
		if id == eodPutID || id == openPutID {
			out = append(out, store.OptionTerms{InstrumentID: id, Right: "P", Strike: "95", Multiplier: "100",
				ExpirationDate: "2027-01-08"})
		}
	}
	return out, nil
}

func (s *chainStore) InstrumentNames(_ context.Context, ids []int64) ([]store.InstrumentName, error) {
	if slices.Contains(ids, chainUnderlying) {
		return []store.InstrumentName{{InstrumentID: chainUnderlying, Type: "stock", Name: "AAPL"}}, nil
	}
	return nil, nil
}

func (s *chainStore) SessionDays(_ context.Context, cal string, from, to contracts.Day) ([]contracts.SessionDay, error) {
	var out []contracts.SessionDay
	for _, d := range s.days {
		if d >= from && d <= to {
			out = append(out, contracts.SessionDay{CalendarID: cal, SessionDay: serialDay(d), IsSession: true})
		}
	}
	return out, nil
}

func (s *chainStore) InsertCandidates(_ context.Context, rows []store.Candidate) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.inserted = append(s.inserted, slices.Clone(rows))
	return len(rows), nil
}

// InsertCandidatesIn records the USD rows, which are the writes of the US job; the JP job writes JPY.
func (s *chainStore) InsertCandidatesIn(ctx context.Context, rows []candidatecur.Row) (int, error) {
	var us []store.Candidate
	for _, r := range rows {
		if r.Currency == "USD" {
			us = append(us, r.Candidate)
		}
	}
	if len(us) > 0 {
		if _, err := s.InsertCandidates(ctx, us); err != nil {
			return 0, err
		}
	}
	return len(rows), nil
}

// writes is a copy of the candidate rows of each run, in order.
func (s *chainStore) writes() [][]store.Candidate {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.inserted)
}

// echoRule is the put rule of the test: one ok row per put quote it is given, so the rows show the chain they
// were computed from.
type echoRule struct{}

func (echoRule) Evaluate(in compute.CandidateInput, _ compute.CandidateParams) []compute.Candidate {
	var out []compute.Candidate
	for _, q := range in.Quotes {
		if q.Right != "P" {
			continue
		}
		out = append(out, compute.Candidate{
			Kind: compute.KindShortPut, Underlying: in.Underlying, InstrumentID: q.InstrumentID, Expiry: q.Expiry,
			DTE: 36, Right: q.Right, Strike: q.Strike, Multiplier: q.Multiplier, Bid: q.Bid, Ask: q.Ask, Spot: in.Spot,
			AnnualizedYield: "0.25", Status: "ok",
		})
	}
	return out
}

// noDividends is the dividend reader of option_candidates built with covered calls: no row for any name.
type noDividends struct{}

func (noDividends) Dividends(context.Context, int, contracts.Day, contracts.Day) ([]contracts.DividendExpectation, error) {
	return nil, nil
}

// chainUSRow is the stored list row of AAPL, the name of the chain store.
func chainUSRow() underlying.Row {
	return listRowsOf(jobs.WatchEntry{Issuer: "cik:0000320193", Market: "US",
		Contract: broker.Contract{SecType: "STK", Symbol: "AAPL", ConID: 265598}})[0]
}

// candidatesFactory is the job factory of run-once and the scheduler over the chain store, with the production
// constructors of option_candidates (newDeps); calls selects the constructor with covered calls (OT_PG_DSN_EVENTS set).
func candidatesFactory(cs *chainStore, clk clock.Clock, calls bool) jobFactory {
	prod := newDeps()
	d := deps{newOptionCandidates: prod.newOptionCandidates, newCandidateRule: func() compute.OptionCandidates { return echoRule{} }}
	if calls {
		withCalls := prod.newOptionCandidatesCalls
		d.newOptionCandidates = func(st optioncandidates.CandidateStores, rule compute.OptionCandidates, watch []jobs.WatchEntry,
			c clock.Clock) (contracts.Job, error) {
			return withCalls(st, dividend.Reader(noDividends{}), rule, watch, c)
		}
	}
	f := jobFactory{d: d, clk: clk, candidates: cs, candOpen: cs}
	f.compute.OptionEod, f.compute.Catalog, f.compute.Terms, f.compute.Names, f.compute.SessionDays = cs, cs, cs, cs, cs
	return f.withList(chainUSRow())
}

func TestWiredCandidatesDeclareUpstream(t *testing.T) {
	t.Parallel()
	clk := fakeClock{time.Date(2026, 12, 3, 15, 0, 0, 0, time.UTC)}
	us := func(calls bool) func(t *testing.T) contracts.Job {
		return func(t *testing.T) contracts.Job {
			t.Helper()
			f := candidatesFactory(newChainStore("2026-12-02", "2026-12-02", "2026-12-03"), clk, calls)
			j, err := f.optionCandidates()
			if err != nil || j == nil {
				t.Fatalf("build option_candidates: %v %v", j, err)
			}
			return j
		}
	}
	jp := func(t *testing.T) contracts.Job {
		t.Helper()
		h := jpHarness(t)
		h.jc.f.candOpen = stubOpen{}
		h.jc.f.candidates = jpWriter{}
		h.jc.f.d.newCurrencyRule = newDeps().newCurrencyRule
		j, _, err := jobFamilies[jobOptionCandidatesJP].build(t.Context(), h.a, h.jc)
		if err != nil || j == nil {
			t.Fatalf("build option_candidates_jp: %v %v\n%s", j, err, h.log.String())
		}
		return j
	}
	cases := []struct {
		name  string
		build func(t *testing.T) contracts.Job
		id    string
		after []string
	}{
		{"option_candidates", us(false), jobOptionCandidates, []string{"option_open"}},
		{"option_candidates with covered calls", us(true), jobOptionCandidates, []string{"option_open"}},
		{"option_candidates_jp", jp, jobOptionCandidatesJP, []string{"option_open_jp"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			j := c.build(t)
			if _, listed := listedOf(j); !listed || j.ID() != c.id {
				t.Fatalf("job %T id %q, want the listed %s", j, j.ID(), c.id)
			}
			dep, ok := j.(runner.Dependent)
			if !ok {
				t.Fatalf("the wired %s (%T) is not a runner.Dependent: the reconciler never re-runs it after %v", c.id, j, c.after)
			}
			if got := dep.After(); !slices.Equal(got, c.after) {
				t.Fatalf("After() = %v, want %v", got, c.after)
			}
		})
	}
}
