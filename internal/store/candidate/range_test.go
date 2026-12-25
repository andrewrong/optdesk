package candidate

import (
	"context"
	"testing"
)

func TestCandidatesRangeChecksBeforeReading(t *testing.T) {
	t.Parallel()
	db := &companyDB{}
	s := &Store{db: db}
	ctx := context.Background()
	if rows, err := s.CandidatesRange(ctx, "2026-11-06", "2026-11-13", []string{"short_put"}, nil); err != nil || len(rows) != 0 {
		t.Errorf("no underlyings: %v, %v", rows, err)
	}
	if ids, err := s.UnderlyingIDs(ctx, nil); err != nil || len(ids) != 0 {
		t.Errorf("no names: %v, %v", ids, err)
	}
	if _, err := s.CandidatesRange(ctx, "2026-11-06", "2026-11-13", []string{"nope"}, []int{7}); err == nil {
		t.Error("an unknown kind is read")
	}
	if _, err := s.CandidatesRange(ctx, "bad", "2026-11-13", []string{"short_put"}, []int{7}); err == nil {
		t.Error("a bad day is read")
	}
	if len(db.args) != 0 {
		t.Errorf("queries = %d", len(db.args))
	}
}
