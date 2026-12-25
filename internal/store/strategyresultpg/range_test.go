package strategyresultpg

import (
	"context"
	"slices"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/strategyresult"
)

type fakeRangeResults struct {
	days  []contracts.Day
	rows  []strategyresult.Row
	calls int
}

func (f *fakeRangeResults) ResultsRange(context.Context, contracts.Day, contracts.Day, string,
	[]int) ([]contracts.Day, []strategyresult.Row, error) {
	f.calls++
	return f.days, f.rows, nil
}

type fakeRangeOld struct {
	rows  []store.Candidate
	calls int
}

func (f *fakeRangeOld) UnderlyingIDs(context.Context, []string) ([]store.InstrumentName, error) {
	return nil, nil
}

func (f *fakeRangeOld) CandidatesRange(context.Context, contracts.Day, contracts.Day, []string,
	[]int) ([]store.Candidate, error) {
	f.calls++
	return slices.Clone(f.rows), nil
}

// TestRangeReaderPicksTableByDay: a day with a result run takes its short puts from the results, even when none is
// of the underlyings asked; the order is day, kind, then the result order.
func TestRangeReaderPicksTableByDay(t *testing.T) {
	t.Parallel()
	row := func(day contracts.Day, kind string, id int, rank int) store.Candidate {
		c := fullCandidate()
		c.SessionDay, c.Kind, c.InstrumentID, c.Rank = day, kind, id, &rank
		return c
	}
	old := &fakeRangeOld{rows: []store.Candidate{
		row("2026-11-13", "short_put", 1, 1), row("2026-11-13", "covered_call", 2, 1),
		row("2026-11-12", "short_put", 3, 1), row("2026-11-11", "short_put", 4, 1),
	}}
	res := &fakeRangeResults{days: []contracts.Day{"2026-11-11", "2026-11-13"}, rows: []strategyresult.Row{
		pack(row("2026-11-13", "short_put", 6, 2)), pack(row("2026-11-13", "short_put", 5, 1)),
	}}
	got, err := NewRangeReader(res, old).CandidatesRange(context.Background(), "2026-11-06", "2026-11-13",
		[]string{"short_put", "covered_call"}, []int{7})
	if err != nil {
		t.Fatal(err)
	}
	var ids []int
	for _, c := range got {
		ids = append(ids, c.InstrumentID)
	}
	if want := []int{5, 6, 2, 3}; !slices.Equal(ids, want) {
		t.Fatalf("instruments = %v, want %v", ids, want)
	}
}

func TestRangeReaderReadsOnlyWhatIsAsked(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name              string
		kinds             []string
		ids               []int
		resCalls, oldCall int
	}{
		{"no underlyings", []string{"short_put"}, nil, 0, 0},
		{"no short puts", []string{"covered_call"}, []int{7}, 0, 1},
	} {
		res, old := &fakeRangeResults{}, &fakeRangeOld{}
		if _, err := NewRangeReader(res, old).CandidatesRange(context.Background(), "2026-11-06", "2026-11-13",
			tc.kinds, tc.ids); err != nil {
			t.Fatal(err)
		}
		if res.calls != tc.resCalls || old.calls != tc.oldCall {
			t.Errorf("%s: result reads %d, old reads %d", tc.name, res.calls, old.calls)
		}
	}
}
