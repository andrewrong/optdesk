//go:build pg

package ops

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/andrewrong/optdesk/internal/store/pgtest"
	"github.com/andrewrong/optdesk/internal/store/runview"
)

// TestMissingContractReasonPg: with migration 0085 applied the code missing_contract is stored, one row per contract
// scope of the same key, and read back; the same code is refused before the migration.
func TestMissingContractReasonPg(t *testing.T) {
	t.Parallel()
	// covers: A7
	ctx := context.Background()
	name := newRunsDatabase(t)
	at := time.Date(2026, 11, 12, 21, 5, 0, 0, time.UTC)
	set := []runview.Reason{
		{Scope: "contract:COST  261218C00720000", Code: "missing_contract", Detail: "no usable quote stored", At: at},
		{Scope: "contract:COST  261218P00720000", Code: "missing_contract", Detail: "no usable quote stored", At: at},
	}
	w, err := OpenRuns(ctx, pgtest.ConnURL(t, name, "ot_runner"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	if err := w.ReplaceReasons(ctx, "2026-11-12", "obs.option_eod", "COST", set); err == nil {
		t.Fatal("missing_contract was stored before migration 0085")
	}
	raw, err := os.ReadFile("../../../migrations/0085_missing_contract_reason.sql")
	if err != nil {
		t.Fatal(err)
	}
	up, _, _ := strings.Cut(string(raw), "-- +goose Down")
	check, _, _ := strings.Cut(up, "GRANT USAGE ON SCHEMA master") // the grants need master.option_contract, which this database lacks
	c, err := pgx.Connect(ctx, pgtest.ConnURL(t, name, ""))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close(ctx) }()
	if _, err := c.Exec(ctx, check); err != nil {
		t.Fatalf("apply 0085: %v", err)
	}
	if err := w.ReplaceReasons(ctx, "2026-11-12", "obs.option_eod", "COST", set); err != nil {
		t.Fatal(err)
	}
	got, err := w.ReasonsOn(ctx, "2026-11-12")
	if err != nil || len(got) != 2 || got[0].Scope != set[0].Scope || got[1].Scope != set[1].Scope || got[0].Code != "missing_contract" {
		t.Fatalf("stored: %+v, %v", got, err)
	}
}
