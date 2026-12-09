package optioncandidates

import (
	"context"
	"reflect"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// recomputer is what a manual re-capture needs of the candidate job: screen the named symbols again and keep the
// rows of the newest run for every other one.
type recomputer interface {
	Recompute(ctx context.Context, day contracts.Day, fresh []string,
		prev func(context.Context, contracts.Day) ([]store.Candidate, error)) contracts.JobResult
}

// yieldOfBid is a rule that passes every quote and yields its bid, so the rank follows the quote.
type yieldOfBid struct{}

func (yieldOfBid) Evaluate(in compute.CandidateInput, _ compute.CandidateParams) []compute.Candidate {
	var out []compute.Candidate
	for _, q := range in.Quotes {
		out = append(out, compute.Candidate{Kind: compute.KindShortPut, Underlying: in.Underlying, InstrumentID: q.InstrumentID,
			Expiry: q.Expiry, DTE: 32, Right: "P", Strike: q.Strike, Multiplier: q.Multiplier, Bid: q.Bid,
			AnnualizedYield: q.Bid, Status: "ok", RankInUnderlying: 1})
	}
	return out
}

// recaptureEnv runs the job once over two underlyings (ABC, DEF) and returns the job, the entries and the rows of
// that first run, which a later run takes as the newest run.
func recaptureEnv(t *testing.T) (*srcEnv, recomputer, []store.Candidate) {
	t.Helper()
	e := newSrcEnv()
	entries := twoUnderlyings(e)
	e.open = []contracts.OptionOpen{openRowOf(7, 11, 1, 2.0, 2.1), openRowOf(8, 21, 1, 1.0, 1.1)}
	e.eod = []contracts.OptionEod{eodRowOf(7, 11, "2026-11-06", 1.5, 1.6, 40), eodRowOf(8, 21, "2026-11-06", 1.7, 1.8, 40)}
	j, err := New(e.stores(true), yieldOfBid{}, entries, fixedClock{})
	if err != nil {
		t.Fatal(err)
	}
	if res := j.Run(context.Background(), runDay, nil); res.Err != nil {
		t.Fatal(res.Err)
	}
	first := append([]store.Candidate(nil), e.written...)
	if len(first) != 2 {
		t.Fatalf("first run wrote %d rows, want 2", len(first))
	}
	e.written, e.inputs = nil, nil
	rc, ok := j.(recomputer)
	if !ok {
		t.Fatal("the candidate job has no Recompute")
	}
	return e, rc, first
}

func previousOf(rows []store.Candidate) func(context.Context, contracts.Day) ([]store.Candidate, error) {
	return func(context.Context, contracts.Day) ([]store.Candidate, error) {
		return append([]store.Candidate(nil), rows...), nil
	}
}

func byInstrument(rows []store.Candidate, id int) store.Candidate {
	for _, r := range rows {
		if r.InstrumentID == id {
			return r
		}
	}
	return store.Candidate{}
}

// covers: A2
func TestRecaptureKeepsOtherNames(t *testing.T) {
	t.Parallel()
	e, rc, first := recaptureEnv(t)
	// ABC is captured anew with a better bid; DEF is not.
	e.open = []contracts.OptionOpen{openRowOf(7, 11, 1, 3.0, 3.1), openRowOf(8, 21, 1, 1.0, 1.1)}
	if res := rc.Recompute(context.Background(), runDay, []string{"ABC"}, previousOf(first)); res.Err != nil {
		t.Fatal(res.Err)
	}
	if len(e.written) != 2 {
		t.Fatalf("recompute wrote %d rows, want the complete run of 2", len(e.written))
	}
	abc, def := byInstrument(e.written, 11), byInstrument(e.written, 21)
	if abc.BidEod != "3" {
		t.Errorf("ABC bid %s, want the new quote 3", abc.BidEod)
	}
	// DEF is as before except its rank and its run id.
	old := byInstrument(first, 21)
	def.Rank, old.Rank, def.RunID, old.RunID = nil, nil, "", ""
	if !reflect.DeepEqual(def, old) {
		t.Errorf("DEF row changed:\n got %+v\nwant %+v", def, old)
	}
	if abc.RunID == "" || abc.RunID != byInstrument(e.written, 21).RunID || abc.RunID == byInstrument(first, 11).RunID {
		t.Errorf("run ids %q and %q, want one new run id for the whole run", abc.RunID, byInstrument(e.written, 21).RunID)
	}
	// Rank is over the whole run: ABC now yields more than DEF.
	if r := byInstrument(e.written, 11).Rank; r == nil || *r != 1 {
		t.Errorf("ABC rank %v, want 1", r)
	}
	if r := byInstrument(e.written, 21).Rank; r == nil || *r != 2 {
		t.Errorf("DEF rank %v, want 2", r)
	}
	if got := e.inputOf("DEF"); got.Underlying == "DEF" {
		t.Error("DEF was screened again")
	}
}

// covers: A3
func TestRecaptureEmptyKeepsPreviousRows(t *testing.T) {
	t.Parallel()
	e, rc, first := recaptureEnv(t)
	// The re-capture of ABC brought nothing usable: the caller names no fresh symbol.
	res := rc.Recompute(context.Background(), runDay, nil, previousOf(first))
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	if len(e.written) != 0 {
		t.Errorf("wrote %d rows, want none: the rows of the newest run stay", len(e.written))
	}
	// A symbol that is fresh but yields no row keeps its previous rows too.
	e.open = []contracts.OptionOpen{openRowOf(7, 11, 3, 0, 0), openRowOf(8, 21, 1, 1.0, 1.1)}
	e.eod = nil
	e.catalog = map[int64]contracts.Day{8: priorDay}
	if res := rc.Recompute(context.Background(), runDay, []string{"ABC"}, previousOf(first)); res.Err != nil {
		t.Fatal(res.Err)
	}
	if len(e.written) != 0 {
		t.Errorf("wrote %d rows for a symbol with no new row, want none", len(e.written))
	}
}
