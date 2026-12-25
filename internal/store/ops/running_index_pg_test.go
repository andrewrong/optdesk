//go:build pg

package ops

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/andrewrong/optdesk/internal/store/pgtest"
)

func explain(t *testing.T, c *pgx.Conn, sql string, args ...any) string {
	t.Helper()
	rows, err := c.Query(context.Background(), "EXPLAIN "+sql, args...)
	if err != nil {
		t.Fatalf("explain: %v", err)
	}
	lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatalf("explain: %v", err)
	}
	return strings.Join(lines, "\n")
}

// The statements a check runs against ops.capture_run read it through an index, never the whole table.
func TestCheckReadsOfCaptureRunUseAnIndexPG(t *testing.T) {
	t.Parallel()
	// covers: A8
	name := newDatabase(t)
	applyMigration(t, pgtest.ConnURL(t, name, ""), "0121_capture_run_running.sql")
	c := connectAs(t, name, "")
	covExec(t, c, `INSERT INTO ops.capture_run (run_id, session_day, dataset_id, subject_key, status)
		SELECT 'r' || n, date '2026-01-01' + n % 300, 'ds', 's' || n, 'done' FROM generate_series(1, 20000) n`)
	covExec(t, c, `ANALYZE ops.capture_run`)
	for what, tc := range map[string]struct {
		sql, index string
		args       []any
	}{
		"live runs": {selectLiveRunsSQL, "capture_run_running", nil},
		"day runs":  {selectRunsSQL, "capture_run_session_day", []any{"2026-03-01"}},
	} {
		plan := explain(t, c, tc.sql, tc.args...)
		if strings.Contains(plan, "Seq Scan") || !strings.Contains(plan, tc.index) {
			t.Errorf("%s does not read through %s:\n%s", what, tc.index, plan)
		}
	}
}
