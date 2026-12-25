//go:build pg

package optionopenpg

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/andrewrong/optdesk/internal/store/pgtest"
)

// The latest plan of each underlying is read in one pass over the day's items: no full scan of the table and no
// second read of it joined back to the first.
func TestPlanReadsItemsOncePG(t *testing.T) {
	t.Parallel()
	// covers: A8
	ctx := context.Background()
	c, err := pgx.Connect(ctx, pgtest.ConnURL(t, newDatabase(t), ""))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close(ctx) }()
	if _, err := c.Exec(ctx, `SET enable_seqscan = off`); err != nil {
		t.Fatal(err)
	}
	rows, err := c.Query(ctx, "EXPLAIN "+selectPlanSQL, "2026-11-11", "0945", []int64{})
	if err != nil {
		t.Fatal(err)
	}
	lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	plan := strings.Join(lines, "\n")
	if strings.Contains(plan, "Seq Scan") || strings.Count(plan, "on option_open_item") != 1 {
		t.Fatalf("plan:\n%s", plan)
	}
}
