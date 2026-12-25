package main

import (
	"context"
	"slices"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/strategyresult"
)

// rangeOldStore is an old candidate store that also reads by underlyings, and records the range reads.
type rangeOldStore struct {
	kindDayCandidates
	read [][]int
}

func (s *rangeOldStore) UnderlyingIDs(_ context.Context, names []string) ([]store.InstrumentName, error) {
	var out []store.InstrumentName
	for _, n := range names {
		out = append(out, store.InstrumentName{InstrumentID: 7, Name: n})
	}
	return out, nil
}

func (s *rangeOldStore) CandidatesRange(_ context.Context, _, _ contracts.Day, _ []string,
	underlyings []int) ([]store.Candidate, error) {
	s.read = append(s.read, slices.Clone(underlyings))
	return nil, nil
}

// rangeResultStore is a result store that also reads by underlyings.
type rangeResultStore struct{ fakeResultStore }

func (*rangeResultStore) ResultsRange(context.Context, contracts.Day, contracts.Day, string,
	[]int) ([]contracts.Day, []strategyresult.Row, error) {
	return nil, nil, nil
}

// covers: A5
func TestTrackingWiredWithRangeReader(t *testing.T) {
	t.Parallel()
	old := &rangeOldStore{}
	cands, err := openResultCandidateWith(
		func(context.Context, string) (resultStore, error) { return &rangeResultStore{}, nil },
		func(context.Context, string) (candidateStore, error) { return old, nil })(t.Context(), "dsn")
	if err != nil {
		t.Fatal(err)
	}
	f := newTrackingFixture(t, store.DSNEnvPages+"=pages-dsn\n")
	f.a.profile.Name = "real"
	f.a.deps.optionTrackingPage = newOptionTrackingPage
	rd := siteReaders{cands: cands, optionLedger: demoTrackingLedger{}, names: namesNone{}}
	if _, err := buildTracking(t.Context(), f.a, trackingClock, "2026-11-05", rd); err != nil {
		t.Fatal(err)
	}
	if len(old.read) != 1 || !slices.Equal(old.read[0], []int{7}) || old.reads.Load() != 0 {
		t.Fatalf("range reads %v, per-day reads %d", old.read, old.reads.Load())
	}
}
