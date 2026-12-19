//go:build pg

package findingpg

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/andrewrong/optdesk/internal/store/pgtest"
)

func applyUp(t *testing.T, c *pgx.Conn, file string) {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	up, _, _ := strings.Cut(string(raw), "-- +goose Down")
	if _, err := c.Exec(context.Background(), up); err != nil {
		t.Fatalf("apply %s: %v", file, err)
	}
}

// covers: A3
func TestQualityCountsOldQuotes(t *testing.T) {
	ctx := context.Background()
	name := newDatabase(t)
	c, err := pgx.Connect(ctx, pgtest.ConnURL(t, name, ""))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close(ctx) })
	// option_eod_r1 has no slot column; the others have one. Row 1 of each is 20 minutes old, row 2 is 13 seconds old.
	for _, v := range []struct{ name, slot string }{{"option_eod_r1", ""}, {"option_open_r1", "1 AS slot,"}, {"quote_snapshot_r1", "1 AS slot,"}} {
		sql := `CREATE OR REPLACE VIEW rd.` + v.name + ` AS SELECT * FROM (VALUES
 (1, '2026-12-14'::date, 'USD', 10, NULL::numeric, NULL::numeric, 5::numeric, 1, 'c1'::text, 1,
  '2026-12-14 21:00:00+00'::timestamptz, '2026-12-14 20:40:00+00'::timestamptz),
 (2, '2026-12-14'::date, 'USD', 11, 1::numeric, 2::numeric, 5::numeric, 1, 'c1'::text, 1,
  '2026-12-14 21:00:13+00'::timestamptz, '2026-12-14 21:00:00+00'::timestamptz)
) t(instrument_id, session_day, currency, slotv, bid, ask, underlying_price, market_data_type, capture_id, last, received_at, event_ts)`
		if v.slot != "" {
			sql = strings.Replace(sql, "slotv", "slot", 1)
		} else {
			sql = strings.Replace(sql, "slotv", "slotv_unused", 1)
		}
		if _, err := c.Exec(ctx, "DROP VIEW IF EXISTS rd."+v.name); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
		if v.name == "option_open_r1" { // the grant of 0073 went with the stub view
			if _, err := c.Exec(ctx, "GRANT SELECT ON rd.option_open_r1 TO ot_w_datacheck"); err != nil {
				t.Fatal(err)
			}
		}
	}
	applyUp(t, c, "../../../migrations/0100_data_check_quote_quality.sql")
	applyUp(t, c, "../../../migrations/0110_data_check_option_eod.sql")
	r, err := OpenQuality(ctx, pgtest.ConnURL(t, name, "ot_w_datacheck"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	got, err := r.Quality(ctx, "2026-12-14", "USD", 1, 10)
	if err != nil {
		t.Fatal(err)
	}
	old := map[string]int{}
	for _, d := range got {
		old[d.Dataset] = d.OldRows
	}
	for _, ds := range []string{"option_eod", "option_open", "quote_snapshot"} {
		if n, ok := old[ds]; !ok || n != 1 {
			t.Errorf("%s old rows = %d (present %v), want 1", ds, n, ok)
		}
	}
}
