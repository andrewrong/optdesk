//go:build pg

package presence_test

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/store/pgtest"
	"github.com/andrewrong/optdesk/internal/store/presence"
)

// The work ledger tells a restated close from the same one: its view of the bars carries the close.
func TestPriceBarCloses(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := pgtest.VolDatabase(t)
	pgtest.VolBar(t, db, 1, "2026-12-01", 17.5)
	r, err := presence.Open(ctx, pgtest.ConnURL(t, db, ""))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })

	got, err := r.View(ctx, presence.PriceBarCloses, "index:VIX", "2026-12-01", "2026-12-31")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Value != "17.5" || string(got[0].Key.Day) != "2026-12-01" {
		t.Fatalf("rows %+v, want the close 17.5 of 12-01", got)
	}
}
