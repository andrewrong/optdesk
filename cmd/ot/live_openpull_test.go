package main

import (
	"context"
	"testing"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/jobs/optioncandidates"
)

// staleRule is rsRule that also blocks a quote of an older capture, as the gate of the real rule does.
type staleRule struct{ rsRule }

func (r *staleRule) Evaluate(in compute.CandidateInput, p compute.CandidateParams) []compute.Candidate {
	out := r.rsRule.Evaluate(in, p)
	late := map[string]bool{}
	for _, q := range in.Quotes {
		late[q.InstrumentID] = q.NotLatestCapture
	}
	for i := range out {
		if late[out[i].InstrumentID] {
			out[i].Status = "blocked"
			out[i].RankInUnderlying = 0
			out[i].Gates = []compute.GateResult{{Gate: "quote", Status: compute.GateBlock, Reason: "stale_quote"}}
		}
	}
	return out
}

func TestRefreshedQuoteNotStaleDuringOpenPull(t *testing.T) {
	t.Parallel()
	// covers: A1
	r := newRsRig(t, map[int64][2]float64{1100: {1.5, 1.5}, 1101: {1.6, 1.6}, 1102: {1.7, 1.7}})
	rule := &staleRule{}
	r.l.d.Rescore = newLiveRescore(optioncandidates.CandidateStores{
		OptionEod: rsChain{}, Catalog: rsChain{}, Terms: rsChain{}, Names: rsChain{}, SessionDays: rsChain{},
	}, rule, nil)
	day, _ := time.Parse(time.DateOnly, liveDay)
	// the open pull stored a snapshot of another stock after the refresh quotes arrived
	r.l.d.Stored = storedRows{{InstrumentID: 900, UnderlyingID: 9, Slot: "0945", Currency: "USD", Status: 1,
		SessionDay: types.SerializableDate{Time: day}, ReceivedAt: liveNoon.Add(time.Minute)}}
	r.l.refresh(t.Context(), []string{"AAPL"})
	for id, c := range r.byID(t) {
		if c.Status != "ok" || firstBlock(c) == "stale_quote" {
			t.Errorf("instrument %d: status %q block %q; want ok on the refreshed quote", id, c.Status, firstBlock(c))
		}
	}
}

func TestRefreshUnaskedContractShowsNoLiveQuote(t *testing.T) {
	t.Parallel()
	// covers: A2
	// the plan has 50 contracts and a call asks 40, so the stored contract 145 is never asked
	r := newRsRig(t, map[int64][2]float64{1100: {1.5, 1.5}})
	r.l.d.Plan = livePlan{liveItems(1, 50)}
	stored := rsStored{rsStoredRows(1, 145)}
	r.l.d.Cands = stored
	r.rows = r.l.candidates(stored)
	r.l.refresh(t.Context(), []string{"AAPL"})
	got := r.byID(t)
	for _, id := range []int{145, 146, 147} {
		c, ok := got[id]
		if !ok {
			t.Fatalf("instrument %d is missing from the rows", id)
		}
		if c.Status == "ok" || c.RankInUnderlying != nil || firstBlock(c) != "no_live_quote" {
			t.Errorf("instrument %d: status %q block %q rank %v; want blocked no_live_quote with no rank", id, c.Status, firstBlock(c), c.RankInUnderlying)
		}
	}
}

func TestRefreshAsksAllShownCards(t *testing.T) {
	t.Parallel()
	// covers: A4
	r := newLiveRig(t, true, liveItems(1, 50), liveNoon)
	// the page shows three cards: contracts 145 to 147, not only the rank 1 one
	r.l.d.Cands = rsStored{rsStoredRows(1, 145)}
	b := &rsBroker{liveBroker: r.brk, bids: map[int64][2]float64{}}
	r.l.d.Dial = func(context.Context) (broker.Broker, error) { return b, nil }
	r.l.refresh(t.Context(), []string{"AAPL"})
	want := []int64{1100, 1145, 1146, 1147, 1101}
	if len(b.asked) < len(want) || !equalIDs(b.asked[:len(want)], want) {
		t.Fatalf("asked %v, want it to start with %v (held, every shown card, then the plan order)", b.asked, want)
	}
}
