package candidate

import (
	"context"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/store/candidatecur"
)

// slotDB is curDB plus the atomic claim of the database: InsertClaimed takes the claim (its first two arguments
// are the key) and the rows together, or neither.
type slotDB struct {
	curDB
	claims map[string]bool
}

func (f *slotDB) InsertClaimed(ctx context.Context, _ string, claim []any, sql string, rows [][]any) (int, error) {
	k := claim[0].(time.Time).Format("2006-01-02") + "|" + claim[1].(string)
	if f.claims[k] {
		return 0, nil
	}
	if f.claims == nil {
		f.claims = map[string]bool{}
	}
	f.claims[k] = true
	return f.InsertAll(ctx, sql, rows)
}

// covers: A2
func TestInsertCandidatesInOneRunPerSlot(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := &slotDB{}
	s := &Store{db: db}
	at := time.Date(2026, 12, 18, 15, 10, 46, 0, time.UTC)
	first, second := curRow("run-a", at, "USD"), curRow("run-b", at.Add(7*time.Second), "USD")
	first.Slot, second.Slot = "option_candidates/short_put.us", "option_candidates/short_put.us"
	if n, err := s.InsertCandidatesIn(ctx, []candidatecur.Row{first}); err != nil || n != 1 {
		t.Fatalf("first run = %d, %v", n, err)
	}
	if n, err := s.InsertCandidatesIn(ctx, []candidatecur.Row{second}); err != nil || n != 0 {
		t.Fatalf("second run of the slot = %d, %v; want 0, nil", n, err)
	}
	if len(db.rows) != 1 {
		t.Fatalf("%d rows stored, want 1", len(db.rows))
	}
}
