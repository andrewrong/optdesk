//go:build pg

package instrument

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/store/pgtest"

	"github.com/andrewrong/optdesk/internal/store/openquote"
)

// TestReconcileIdentityPg runs the terms revision as the writer role on a real database: a new version, the closed
// old one, the exclusion row, the same revision twice, and a rolled-back one.
func TestReconcileIdentityPg(t *testing.T) { // covers: A7
	name := newTermsDatabase(t)
	applyMigration(t, pgtest.ConnURL(t, name, ""), "0084_option_listing_reconcile.sql")
	owner := connectAs(t, name, "")
	ctx := context.Background()
	if _, err := owner.Exec(ctx, insertTerms, int64(1), nil); err != nil {
		t.Fatal(err)
	}
	rev, ok := openMaster(t, name).(openquote.OptionTermsReviser)
	if !ok {
		t.Fatal("the instrument store is not an OptionTermsReviser")
	}
	r := openquote.OptionTermsRevision{InstrumentID: 1, Strike: "430", Multiplier: "100", Day: "2026-11-24", Reason: "terms changed"}
	for i := range 2 { // the same day's reconcile twice
		changed, err := rev.ReviseOptionTerms(ctx, r)
		if err != nil || changed != (i == 0) {
			t.Fatalf("run %d: changed=%v err=%v", i, changed, err)
		}
	}
	var versions, current, closed, excl int
	var strike string
	err := owner.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE valid_to IS NULL), count(*) FILTER (WHERE valid_to IS NOT NULL),
  max(strike::text) FILTER (WHERE valid_to IS NULL) FROM master.option_terms WHERE instrument_id = 1`).Scan(&versions, &current, &closed, &strike)
	if err != nil || versions != 2 || current != 1 || closed != 1 || strike != "430" {
		t.Fatalf("versions=%d current=%d closed=%d strike=%s err=%v", versions, current, closed, strike, err)
	}
	var from, reason string
	if err := owner.QueryRow(ctx, `SELECT count(*) OVER (), from_session_day::text, reason FROM master.option_capture_exclusion
WHERE instrument_id = 1`).Scan(&excl, &from, &reason); err != nil || excl != 1 || from != "2026-11-24" || reason != "terms changed" {
		t.Fatalf("exclusion rows=%d from=%s reason=%s err=%v", excl, from, reason, err)
	}
	// a bad day is refused before any statement
	bad := r
	bad.Strike, bad.Day = "400", "not-a-day"
	if _, err := rev.ReviseOptionTerms(ctx, bad); err == nil {
		t.Fatal("a bad day was accepted")
	}
	if err := owner.QueryRow(ctx, `SELECT count(*) FROM master.option_terms WHERE instrument_id = 1`).Scan(&versions); err != nil || versions != 2 {
		t.Fatalf("versions after the refused revision = %d, %v", versions, err)
	}
	// the writer cannot rewrite history: only valid_to is updatable
	w := connectAs(t, name, "ot_w_master")
	mustFail(t, w, `UPDATE master.option_terms SET strike = 1 WHERE instrument_id = 1`)
}
