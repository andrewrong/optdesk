//go:build pg

package workitempg

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/andrewrong/optdesk/internal/store/pgtest"
)

// covers: A8
func TestDueQueryUsesTheOpenIndex(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	name := newDatabase(t)
	conn, err := pgx.Connect(ctx, pgtest.ConnURL(t, name, "ot_runner"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	// A table of a test is small enough to scan: the plan must still be able to go by the index.
	if _, err := conn.Exec(ctx, "SET enable_seqscan = off"); err != nil {
		t.Fatal(err)
	}
	rows, err := conn.Query(ctx, "EXPLAIN "+dueSQL, at, 100)
	if err != nil {
		t.Fatal(err)
	}
	lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	plan := strings.Join(lines, "\n")
	if !strings.Contains(plan, "work_item_open_idx") || strings.Contains(plan, "Seq Scan") {
		t.Fatalf("the due query does not go by the index of the open items:\n%s", plan)
	}
}
