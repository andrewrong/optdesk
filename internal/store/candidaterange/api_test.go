package candidaterange

import (
	"context"
	"slices"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/strategyresult"
)

type fake struct{ rows []store.Candidate }

func (fake) UnderlyingIDs(_ context.Context, names []string) ([]store.InstrumentName, error) {
	out := []store.InstrumentName{}
	for i, n := range names {
		out = append(out, store.InstrumentName{InstrumentID: int64(i + 1), Name: n})
	}
	return out, nil
}

func (f fake) CandidatesRange(_ context.Context, _, _ contracts.Day, _ []string,
	underlyings []int) ([]store.Candidate, error) {
	out := []store.Candidate{}
	for _, r := range f.rows {
		if slices.Contains(underlyings, r.UnderlyingID) {
			out = append(out, r)
		}
	}
	return out, nil
}

func (fake) ResultsRange(context.Context, contracts.Day, contracts.Day, string,
	[]int) ([]contracts.Day, []strategyresult.Row, error) {
	return []contracts.Day{"2026-11-06"}, nil, nil
}

var (
	_ Reader       = fake{}
	_ ResultReader = fake{}
)

// TestCandidateRangeContractFake: a fake of the interfaces compiles and a caller drives both.
func TestCandidateRangeContractFake(t *testing.T) {
	t.Parallel()
	var r Reader = fake{rows: []store.Candidate{{UnderlyingID: 1}, {UnderlyingID: 2}}}
	ids, err := r.UnderlyingIDs(context.Background(), []string{"AAPL"})
	if err != nil || len(ids) != 1 {
		t.Fatalf("ids = %v, %v", ids, err)
	}
	got, err := r.CandidatesRange(context.Background(), "2026-11-03", "2026-11-10", nil, []int{int(ids[0].InstrumentID)})
	if err != nil || len(got) != 1 || got[0].UnderlyingID != 1 {
		t.Fatalf("rows = %v, %v", got, err)
	}
}
