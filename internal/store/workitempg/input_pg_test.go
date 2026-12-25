//go:build pg

package workitempg

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/store/pgtest"
	"github.com/andrewrong/optdesk/internal/store/workitemapi"
)

// The migration adds the two columns to a ledger with rows: an old row keeps its state and reads with no hash, and
// takes one by Update.
func TestWorkItemInputColumnsMigratePG(t *testing.T) {
	t.Parallel()
	// covers: A7
	ctx := context.Background()
	name := pgtest.NewDatabase(t, []string{"ot_owner", "ot_ro_pages", "ot_runner"}, "0118_work_item.sql")
	admin := pgtest.ConnAs(t, name)
	if _, err := admin.Exec(ctx, `INSERT INTO ops.work_item (dataset_id, subject_key, day, state, attempts, next_try_at)
VALUES ('d', 'old', '2026-12-01', 'retry', 2, '2026-12-25T10:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	dir, err := pgtest.MigrationsDir()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "0122_work_item_input.sql"))
	if err != nil {
		t.Fatal(err)
	}
	up, _, _ := strings.Cut(string(raw), "-- +goose Down")
	if _, err := admin.Exec(ctx, strings.Replace(up, "-- +goose Up", "", 1)); err != nil {
		t.Fatal(err)
	}
	s := open(t, name)
	key := workitemapi.Key{DatasetID: "d", SubjectKey: "old", Day: "2026-12-01"}
	it := get(t, s, key)
	if it.State != workitemapi.StateRetry || it.Attempts != 2 || !it.NextTryAt.Equal(at) || it.InputHash != "" ||
		it.FormulaVersion != 0 {
		t.Fatalf("old row %+v", it)
	}
	it.State, it.InputHash, it.FormulaVersion = workitemapi.StateDone, "abc", 3
	if err := s.Update(ctx, []workitemapi.Item{it}); err != nil {
		t.Fatal(err)
	}
	if got := get(t, s, key); got.InputHash != "abc" || got.FormulaVersion != 3 || got.State != workitemapi.StateDone {
		t.Fatalf("updated row %+v", got)
	}
}
