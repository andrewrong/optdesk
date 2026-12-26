package optioncandidates

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/candidatecur"
)

// keptStore holds the rows of the newest run of the day and notes what is written.
type keptStore struct {
	held, written []candidatecur.Row
}

func (s *keptStore) CandidatesIn(_ context.Context, _ contracts.Day, kind, currency string) ([]candidatecur.Row, error) {
	out := []candidatecur.Row{}
	for _, r := range s.held {
		if r.Kind == kind && r.Currency == currency {
			out = append(out, r)
		}
	}
	return out, nil
}

func (s *keptStore) InsertCandidates(context.Context, []store.Candidate) (int, error) { return 0, nil }

func (s *keptStore) InsertCandidatesIn(_ context.Context, rows []candidatecur.Row) (int, error) {
	s.written = append(s.written, rows...)
	return len(rows), nil
}

// covers: A2
func TestRunOfOneStockKeepsTheRowsOfTheOthers(t *testing.T) {
	t.Parallel()
	f := newFakes()
	other := jobs.WatchEntry{Issuer: "cik:0000000002", Market: "US", BuyPrice: "10",
		Contract: broker.Contract{Symbol: "XYZ", SecType: "STK"}}
	held := func(issuer string, id int) candidatecur.Row {
		yield := "0.5"
		return candidatecur.Row{Currency: "USD", SessionDay: runDay, RunID: "old",
			Kind: "short_put", Issuer: issuer, InstrumentID: id, Status: "ok", AnnualizedYield: &yield, Strike: "1"}
	}
	kept := &keptStore{held: []candidatecur.Row{held(usEntry().Issuer, 99), held(other.Issuer, 55)}}
	st := f.stores()
	st.Candidates = kept
	j := build(t, st, f, usEntry(), other)

	res := j.Run(context.Background(), runDay,
		[]contracts.ExpectedKey{{DatasetID: datasetID, SubjectKey: usEntry().Issuer}})
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	ids := map[int]string{}
	for _, r := range kept.written {
		ids[r.InstrumentID] = r.Slot
		if r.RunID == "old" {
			t.Errorf("row %d is still of the old run", r.InstrumentID)
		}
	}
	if len(ids) != 2 || len(kept.written) != 2 {
		t.Fatalf("written = %v, want the new row 11 of the named stock and row 55 of the other", ids)
	}
	if _, ok := ids[55]; !ok {
		t.Errorf("the row of the other stock is lost: %v", ids)
	}
	if ids[11] != "" {
		t.Errorf("a run of one stock claims the slot %q", ids[11])
	}
}
