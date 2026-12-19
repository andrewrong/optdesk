package main

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/optioncandidates"
	"github.com/andrewrong/optdesk/internal/store"
)

// rsStored is the stored candidate reader of a page: the same rows on any day and kind.
type rsStored struct{ rows []store.Candidate }

func (s rsStored) Candidates(context.Context, contracts.Day, string) ([]store.Candidate, error) {
	return append([]store.Candidate{}, s.rows...), nil
}

// rsStoredRows are three ok short puts of AAPL (underlying 1) stored by the close run, with a stale bid of 1.2.
func rsStoredRows(under, first int) []store.Candidate {
	buy, yield := "95", "0.1"
	var out []store.Candidate
	for i := range 3 {
		rank := i + 1
		out = append(out, store.Candidate{
			SessionDay: liveDay, RunID: "stored", Kind: "short_put", InstrumentID: first + i, Issuer: "cik:1", UnderlyingID: under,
			Expiry: "2026-12-18", DTE: 37, Right: "put", Strike: strconv.Itoa(100 + i), Multiplier: 100, BidEod: "1.2",
			BuyPrice: &buy, AnnualizedYield: &yield, Status: "ok", Gates: "[]", Marks: "[]", Fits: "{}",
			Rank: &rank, RankInUnderlying: &rank, ComputedAt: liveNoon.Add(-6 * time.Hour),
		})
	}
	return out
}

// rsRule is a candidate rule that is small enough to read: a quote whose ask is more than 0.5 above its bid is
// blocked wide_spread, every other quote is ok with a yield of 0.2. It keeps what it was given.
type rsRule struct {
	mu     sync.Mutex
	inputs []compute.CandidateInput
}

func (r *rsRule) Evaluate(in compute.CandidateInput, _ compute.CandidateParams) []compute.Candidate {
	r.mu.Lock()
	r.inputs = append(r.inputs, in)
	r.mu.Unlock()
	var out []compute.Candidate
	rank := 0
	for _, q := range in.Quotes {
		c := compute.Candidate{
			Kind: compute.KindShortPut, Underlying: in.Underlying, InstrumentID: q.InstrumentID, Expiry: q.Expiry, DTE: 37,
			Right: "P", Strike: q.Strike, Multiplier: q.Multiplier, Bid: q.Bid, Ask: q.Ask, Spot: in.Spot,
			AnnualizedYield: "0.2", Status: "ok",
		}
		bid, _ := strconv.ParseFloat(q.Bid, 64)
		ask, _ := strconv.ParseFloat(q.Ask, 64)
		if ask-bid > 0.5 {
			c.Status = "blocked"
			c.Gates = []compute.GateResult{{Gate: "quote", Status: compute.GateBlock, Reason: "wide_spread"}}
		} else {
			rank++
			c.RankInUnderlying = rank
		}
		out = append(out, c)
	}
	return out
}

// rsChain is the chain stores of the candidate job for AAPL: three puts of underlying 1, ids 100 to 102.
type rsChain struct{}

func (rsChain) OptionEod(context.Context, int64, contracts.Day, contracts.Day) ([]contracts.OptionEod, error) {
	return nil, nil
}

func (rsChain) OptionEodLatest(context.Context, contracts.Day) ([]store.OptionEodLatest, error) {
	return []store.OptionEodLatest{{UnderlyingID: 1, SessionDay: liveDay}}, nil
}

func (rsChain) OptionTerms(_ context.Context, ids []int64) ([]store.OptionTerms, error) {
	var out []store.OptionTerms
	for _, id := range ids {
		out = append(out, store.OptionTerms{InstrumentID: id, Right: "P", Strike: strconv.FormatInt(id, 10), Multiplier: "100", ExpirationDate: "2026-12-18"})
	}
	return out, nil
}

func (rsChain) InstrumentNames(context.Context, []int64) ([]store.InstrumentName, error) {
	return []store.InstrumentName{{InstrumentID: 1, Type: "stock", Name: "AAPL"}}, nil
}

func (rsChain) SessionDays(_ context.Context, cal string, _, _ contracts.Day) ([]contracts.SessionDay, error) {
	d, _ := time.Parse(time.DateOnly, liveDay)
	return []contracts.SessionDay{{CalendarID: cal, SessionDay: types.SerializableDate{Time: d}, IsSession: true,
		OpenAt: time.Date(2026, 11, 11, 14, 30, 0, 0, time.UTC), CloseAt: time.Date(2026, 11, 11, 21, 0, 0, 0, time.UTC)}}, nil
}

// rsBroker answers the option quotes of the contracts in bids (bid, ask by contract id) and no data for the others;
// it keeps the order the option contracts were asked in.
type rsBroker struct {
	*liveBroker
	bids  map[int64][2]float64
	mu    sync.Mutex
	asked []int64
}

func (b *rsBroker) Snapshot(ctx context.Context, k broker.Kind, cs []broker.Contract) ([]broker.Quote, error) {
	if len(cs) > 0 && cs[0].SecType == "STK" {
		return b.liveBroker.Snapshot(ctx, k, cs)
	}
	out := make([]broker.Quote, len(cs))
	for i, c := range cs {
		b.mu.Lock()
		b.asked = append(b.asked, c.ConID)
		b.mu.Unlock()
		out[i] = broker.Quote{Contract: c, Status: broker.StatusNoData}
		if p, ok := b.bids[c.ConID]; ok {
			bid, ask := p[0], p[1]
			out[i] = broker.Quote{Contract: c, Status: broker.StatusOK, Bid: &bid, Ask: &ask, ReceivedAt: liveNoon}
		}
	}
	return out, nil
}

// rsRig is a live rig for AAPL whose refresh recomputes the stored rows with the rule rsRule.
type rsRig struct {
	*liveRig
	rule   *rsRule
	rows   store.CandidateReader
	option *rsBroker
}

func newRsRig(t *testing.T, bids map[int64][2]float64) *rsRig {
	t.Helper()
	r := &rsRig{liveRig: newLiveRig(t, true, liveItems(1, 3), liveNoon), rule: &rsRule{}}
	spot := 105.0
	r.brk.spot = &spot
	r.option = &rsBroker{liveBroker: r.brk, bids: bids}
	r.l.d.Dial = func(context.Context) (broker.Broker, error) { return r.option, nil }
	stored := rsStored{rsStoredRows(1, 100)}
	r.l.d.Cands = stored
	r.l.d.Rescore = newLiveRescore(optioncandidates.CandidateStores{
		OptionEod: rsChain{}, Catalog: rsChain{}, Terms: rsChain{}, Names: rsChain{}, SessionDays: rsChain{},
	}, r.rule, nil)
	r.rows = r.l.candidates(stored)
	return r
}

func (r *rsRig) byID(t *testing.T) map[int]store.Candidate {
	t.Helper()
	rows, err := r.rows.Candidates(t.Context(), liveDay, "short_put")
	if err != nil {
		t.Fatal(err)
	}
	out := map[int]store.Candidate{}
	for _, c := range rows {
		out[c.InstrumentID] = c
	}
	return out
}

func firstBlock(c store.Candidate) string {
	_, rest, ok := strings.Cut(c.Gates, `"status":"block","reason":"`)
	if !ok {
		return ""
	}
	reason, _, _ := strings.Cut(rest, `"`)
	return reason
}

func TestRefreshRecomputesCandidate(t *testing.T) {
	t.Parallel()
	// covers: A1
	r := newRsRig(t, map[int64][2]float64{1100: {1.5, 1.5}, 1101: {1.6, 1.6}, 1102: {1.7, 1.7}})
	r.l.refresh(t.Context(), []string{"AAPL"})
	got := r.byID(t)
	for id, bid := range map[int]string{100: "1.5", 101: "1.6", 102: "1.7"} {
		c, ok := got[id]
		if !ok {
			t.Fatalf("instrument %d is missing from the rows", id)
		}
		if c.BidEod != bid || c.Spot == nil || *c.Spot != "105" || c.Status != "ok" ||
			c.AnnualizedYield == nil || *c.AnnualizedYield != "0.2" {
			t.Errorf("instrument %d: bid %q spot %v status %q yield %v; want the refreshed bid %s on spot 105, ok, 0.2",
				id, c.BidEod, c.Spot, c.Status, c.AnnualizedYield, bid)
		}
		if !c.ComputedAt.Equal(liveNoon) {
			t.Errorf("instrument %d: computed at %v, want the instant the refresh finished %v", id, c.ComputedAt, liveNoon)
		}
	}
}

func TestRefreshBlocksFormerlyOkContract(t *testing.T) {
	t.Parallel()
	// covers: A2
	r := newRsRig(t, map[int64][2]float64{1100: {1.5, 1.5}, 1101: {1.0, 2.0}, 1102: {1.7, 1.7}})
	r.l.refresh(t.Context(), []string{"AAPL"})
	got := r.byID(t)
	c := got[101]
	if c.Status != "blocked" || firstBlock(c) != "wide_spread" || c.RankInUnderlying != nil {
		t.Errorf("instrument 101: status %q block %q rank %v; want blocked wide_spread with no rank", c.Status, firstBlock(c), c.RankInUnderlying)
	}
	if c := got[100]; c.Status != "ok" || c.RankInUnderlying == nil || *c.RankInUnderlying != 1 {
		t.Errorf("instrument 100 is the card: %+v", c)
	}
}

func TestRefreshMissingQuoteGivesNoAdvice(t *testing.T) {
	t.Parallel()
	// covers: A3
	r := newRsRig(t, map[int64][2]float64{1100: {1.5, 1.5}, 1101: {1.6, 1.6}}) // no quote for 102
	r.l.refresh(t.Context(), []string{"AAPL"})
	got := r.byID(t)
	c := got[102]
	if c.Status == "ok" || c.RankInUnderlying != nil || firstBlock(c) != "no_live_quote" {
		t.Errorf("instrument 102: status %q block %q rank %v; want blocked no_live_quote with no rank", c.Status, firstBlock(c), c.RankInUnderlying)
	}
	if got[100].Status != "ok" || got[101].Status != "ok" {
		t.Errorf("the quoted contracts were not recomputed: %q %q", got[100].Status, got[101].Status)
	}
}

func TestRefreshFailureKeepsStoredQuotesWithoutAdvice(t *testing.T) {
	t.Parallel()
	r := newRsRig(t, nil)
	r.l.d.Dial = func(context.Context) (broker.Broker, error) { return nil, errors.New("down") }
	r.l.refresh(t.Context(), []string{"AAPL"})
	for id, c := range r.byID(t) {
		if c.Status == "ok" || c.RankInUnderlying != nil || firstBlock(c) != "refresh_failed" {
			t.Errorf("instrument %d: status %q block %q rank %v; want blocked with the refresh failure", id, c.Status, firstBlock(c), c.RankInUnderlying)
		}
		if c.BidEod != "1.2" || !c.ComputedAt.Equal(liveNoon.Add(-6*time.Hour)) {
			t.Errorf("instrument %d: the stored quote and its time were not kept: bid %q at %v", id, c.BidEod, c.ComputedAt)
		}
	}
}

func TestRefreshWithoutAClickLeavesTheStoredRows(t *testing.T) {
	t.Parallel()
	r := newRsRig(t, nil)
	for id, c := range r.byID(t) {
		if c.Status != "ok" || c.BidEod != "1.2" || firstBlock(c) != "" {
			t.Errorf("instrument %d changed before any refresh: %+v", id, c)
		}
	}
}

func TestRefreshAsksShownCardsFirst(t *testing.T) {
	t.Parallel()
	// covers: A4
	cases := []struct {
		name string
		rig  func(t *testing.T) (*liveRig, *rsBroker)
		sym  string
		want []int64
	}{
		{"US", func(t *testing.T) (*liveRig, *rsBroker) {
			r := newLiveRig(t, true, liveItems(1, 50), liveNoon)
			card := rsStoredRows(1, 130)[:1] // the card of the page is plan contract 130
			r.l.d.Cands = rsStored{card}
			return r, nil
		}, "AAPL", []int64{1100, 1130, 1101}},
		{"JP", func(t *testing.T) (*liveRig, *rsBroker) {
			r := newLiveRig(t, true, nil, time.Date(2026, 11, 11, 1, 0, 0, 0, time.UTC))
			r.l.d.Calendar = tokyoOnlyCal{}
			r.l.d.Plan = jpPlan{n: 50}
			r.l.d.Insts = jpInsts{}
			r.l.d.CandsJP = rsStored{rsStoredRows(7, 730)[:1]}
			return r, nil
		}, "4063", []int64{1700, 1730, 1701}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r, _ := c.rig(t)
			b := &rsBroker{liveBroker: r.brk, bids: map[int64][2]float64{}}
			r.l.d.Dial = func(context.Context) (broker.Broker, error) { return b, nil }
			r.l.refresh(t.Context(), []string{c.sym})
			if len(b.asked) < len(c.want) || !equalIDs(b.asked[:len(c.want)], c.want) {
				t.Fatalf("asked %v, want it to start with %v (held, the card, then the plan order)", b.asked, c.want)
			}
		})
	}
}

func equalIDs(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
