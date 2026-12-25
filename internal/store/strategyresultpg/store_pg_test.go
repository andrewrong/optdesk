//go:build pg

package strategyresultpg

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/store/pgtest"

	"github.com/jackc/pgx/v5"

	"github.com/andrewrong/optdesk/internal/store/strategyresult"
)

// newDatabase makes a throwaway database with the roles, the schemas rd and the migration, dropped in
// t.Cleanup.
func newDatabase(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	name := pgtest.NewDatabase(t, []string{"ot_owner", "ot_ro_pages", "ot_w_candidate", "ot_runner"})
	raw, err := os.ReadFile("../../../migrations/0042_strategy_result.sql")
	if err != nil {
		t.Fatal(err)
	}
	up, _, _ := strings.Cut(string(raw), "-- +goose Down")
	c, err := pgx.Connect(ctx, pgtest.ConnURL(t, name, ""))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close(ctx) })
	if _, err := c.Exec(ctx, `CREATE SCHEMA IF NOT EXISTS rd`); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Exec(ctx, strings.Replace(up, "-- +goose Up", "", 1)); err != nil {
		t.Fatalf("apply migration: %v", err)
	}
	return name
}

func TestStrategyResultRolesAndView(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	name := newDatabase(t)
	st, err := Open(ctx, pgtest.ConnURL(t, name, "ot_w_candidate"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	rank := 1
	in := strategyresult.Row{SessionDay: "2026-11-13", RunID: "r1", Strategy: "short_put", RuleVersion: "put_v1",
		ParamHash: "h", Key: "42", UnderlyingID: 7, Status: "ok", Rank: &rank, Legs: "[]", Checks: "[]", Facts: "{}",
		ComputedAt: time.Date(2026, 11, 13, 15, 0, 0, 0, time.UTC)}
	if n, err := st.InsertResults(ctx, []strategyresult.Row{in}); err != nil || n != 1 {
		t.Fatalf("insert = %d, %v", n, err)
	}
	if n, err := st.InsertResults(ctx, []strategyresult.Row{in}); err != nil || n != 0 {
		t.Fatalf("repeat insert = %d, %v", n, err)
	}
	got, err := st.Results(ctx, "2026-11-13", "short_put")
	if err != nil || len(got) != 1 || got[0].Key != "42" || got[0].Rank == nil || *got[0].Rank != 1 || got[0].RankInUnderlying != nil {
		t.Fatalf("results = %+v, %v", got, err)
	}

	pages, err := pgx.Connect(ctx, pgtest.ConnURL(t, name, "ot_ro_pages"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pages.Close(ctx) })
	var n int
	if err := pages.QueryRow(ctx, `SELECT count(*) FROM rd.strategy_result_r1`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("ot_ro_pages view read = %d, %v", n, err)
	}
	if _, err := pages.Exec(ctx, `INSERT INTO strategy.result SELECT * FROM rd.strategy_result_r1`); err == nil {
		t.Error("ot_ro_pages inserted into strategy.result")
	}
	if err := pages.QueryRow(ctx, `SELECT count(*) FROM strategy.result`).Scan(&n); err == nil {
		t.Error("ot_ro_pages read strategy.result")
	}

	runner, err := pgx.Connect(ctx, pgtest.ConnURL(t, name, "ot_runner"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runner.Close(ctx) })
	if err := runner.QueryRow(ctx, `SELECT count(*) FROM rd.strategy_result_r1`).Scan(&n); err == nil {
		t.Error("ot_runner read the view")
	}
}
