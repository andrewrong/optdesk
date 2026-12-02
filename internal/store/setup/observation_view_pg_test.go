//go:build pg

package setup

import "testing"

// TestRunnerReadsObservationView: ot_runner reads rd.observation_view_r1 and cannot write it.
func TestRunnerReadsObservationView(t *testing.T) {
	t.Parallel()
	ctx, c := sessionDayDB(t)
	var ok bool
	if err := c.QueryRow(ctx, `SELECT has_table_privilege('ot_runner', 'rd.observation_view_r1', 'SELECT')`).Scan(&ok); err != nil || !ok {
		t.Fatalf("ot_runner SELECT on rd.observation_view_r1 = %v, %v; want true", ok, err)
	}
	if err := asRole(ctx, t, c, "ot_runner", `SELECT count(*) FROM rd.observation_view_r1`); err != nil {
		t.Errorf("select as ot_runner: %v", err)
	}
	if err := asRole(ctx, t, c, "ot_runner", `INSERT INTO rd.observation_view_r1 SELECT * FROM rd.observation_view_r1`); err == nil {
		t.Error("insert as ot_runner succeeded; want permission error")
	}
}
