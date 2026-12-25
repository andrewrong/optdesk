//go:build pg

package hoursnoticepg

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/store/pgtest"

	"github.com/jackc/pgx/v5"

	"github.com/andrewrong/optdesk/internal/store/hoursnotice"
)

// newDatabase makes a throwaway database with the roles, the schemas master and rd and the migration, dropped in
// t.Cleanup.
func newDatabase(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	name := pgtest.NewDatabase(t, []string{"ot_owner", "ot_ro_pages", "ot_w_master"})
	raw, err := os.ReadFile(migrationFile)
	if err != nil {
		t.Fatal(err)
	}
	up, _, _ := strings.Cut(string(raw), "-- +goose Down")
	c, err := pgx.Connect(ctx, pgtest.ConnURL(t, name, ""))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close(ctx) })
	if _, err := c.Exec(ctx, `CREATE SCHEMA IF NOT EXISTS master; CREATE SCHEMA IF NOT EXISTS rd`); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Exec(ctx, strings.Replace(up, "-- +goose Up", "", 1)); err != nil {
		t.Fatalf("apply migration: %v", err)
	}
	return name
}

func openStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(context.Background(), pgtest.ConnURL(t, newDatabase(t), "ot_w_master"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func nt(market, day, ours, ibkr string) hoursnotice.Notice {
	return hoursnotice.Notice{Market: market, Day: day, Ours: ours, IBKR: ibkr}
}

func TestReplaceInsertsAndReadsInOrder(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := openStore(t)
	rows := []hoursnotice.Notice{nt("XNYS", "2026-11-27", "0930-1300", "CLOSED"), nt("XNYS", "2026-11-26", "0930-1600", "CLOSED")}
	if err := st.Replace(ctx, "XNYS", rows); err != nil {
		t.Fatal(err)
	}
	got, err := st.Notices(ctx)
	if err != nil || len(got) != 2 || got[0] != rows[1] || got[1] != rows[0] {
		t.Fatalf("rows = %+v, %v", got, err)
	}
}

func TestReplaceTwiceWithSameRowsChangesNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := openStore(t)
	rows := []hoursnotice.Notice{nt("XNYS", "2026-11-27", "0930-1300", "CLOSED")}
	for i := 0; i < 2; i++ {
		if err := st.Replace(ctx, "XNYS", rows); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := st.Notices(ctx); len(got) != 1 || got[0] != rows[0] {
		t.Fatalf("rows = %+v", got)
	}
}

func TestReplaceWithFewerRowsDropsTheMissingDays(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := openStore(t)
	rows := []hoursnotice.Notice{nt("XNYS", "2026-11-26", "a", "b"), nt("XNYS", "2026-11-27", "c", "d")}
	if err := st.Replace(ctx, "XNYS", rows); err != nil {
		t.Fatal(err)
	}
	if err := st.Replace(ctx, "XNYS", rows[1:]); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.Notices(ctx); len(got) != 1 || got[0] != rows[1] {
		t.Fatalf("rows = %+v", got)
	}
}

func TestReplaceOfOneMarketLeavesTheOtherAlone(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := openStore(t)
	jp := nt("XTKS", "2026-11-24", "0900-1530", "0900-1500")
	if err := st.Replace(ctx, "XTKS", []hoursnotice.Notice{jp}); err != nil {
		t.Fatal(err)
	}
	if err := st.Replace(ctx, "XNYS", []hoursnotice.Notice{nt("XNYS", "2026-11-27", "a", "b")}); err != nil {
		t.Fatal(err)
	}
	if err := st.Replace(ctx, "XNYS", nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.Notices(ctx); len(got) != 1 || got[0] != jp {
		t.Fatalf("rows = %+v", got)
	}
}
