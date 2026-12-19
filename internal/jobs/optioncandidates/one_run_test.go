package optioncandidates

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/candidatecur"
)

// covers: A1
func TestOneRunPerSessionSlot(t *testing.T) {
	t.Parallel()
	f := newFakes()
	j := build(t, f.stores(), f, usEntry())
	first := j.Run(context.Background(), runDay, nil)
	if first.Err != nil || first.Returned != 1 {
		t.Fatalf("first run %+v", first)
	}
	// the same slot triggered again, e.g. by a second scheduler process after a deploy
	second := j.Run(context.Background(), runDay, nil)
	if second.Err != nil {
		t.Fatalf("second run failed: %v", second.Err)
	}
	if second.Returned != 0 {
		t.Fatalf("second run returned %d rows, want it skipped", second.Returned)
	}
	if len(f.written) != 1 {
		t.Fatalf("%d writes, want 1", len(f.written))
	}
}

// covers: A1
func TestFailedRunDoesNotClaimSlot(t *testing.T) {
	t.Parallel()
	f := newFakes()
	j := build(t, f.stores(), f, usEntry())
	f.writeErr = context.DeadlineExceeded
	if res := j.Run(context.Background(), runDay, nil); res.Err == nil {
		t.Fatal("want the write error")
	}
	f.writeErr = nil
	if res := j.Run(context.Background(), runDay, nil); res.Err != nil || res.Returned != 1 {
		t.Fatalf("retry after a failed run %+v", res)
	}
}

// slotStore is a candidate store shared by two scheduler processes: like the database it keeps one claim per
// (session day, slot) and writes the rows of the claim holder only.
type slotStore struct {
	mu     sync.Mutex
	claims map[string]bool
	rows   []candidatecur.Row
}

func (s *slotStore) InsertCandidates(context.Context, []store.Candidate) (int, error) {
	return 0, errors.New("row written without currency")
}

func (s *slotStore) InsertCandidatesIn(_ context.Context, rows []candidatecur.Row) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if rows[0].Slot != "" {
		k := string(rows[0].SessionDay) + "|" + rows[0].Slot
		if s.claims[k] {
			return 0, nil
		}
		if s.claims == nil {
			s.claims = map[string]bool{}
		}
		s.claims[k] = true
	}
	s.rows = append(s.rows, rows...)
	return len(rows), nil
}

// covers: A1
func TestOneRunPerSessionSlotTwoProcesses(t *testing.T) {
	t.Parallel()
	// the 2026-12-18 duplicate: the old and the new scheduler process each ran the open slot, 7 seconds apart
	f := newFakes()
	shared := &slotStore{}
	st := f.stores()
	st.Candidates = shared
	oldProc := build(t, st, f, usEntry())
	newProc := build(t, st, f, usEntry())
	if res := oldProc.Run(context.Background(), runDay, nil); res.Err != nil || res.Returned != 1 {
		t.Fatalf("first process %+v", res)
	}
	if res := newProc.Run(context.Background(), runDay, nil); res.Err != nil {
		t.Fatalf("second process failed: %v", res.Err)
	}
	if len(shared.rows) != 1 {
		t.Fatalf("%d rows stored, want 1", len(shared.rows))
	}
}
