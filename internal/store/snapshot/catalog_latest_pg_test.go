//go:build pg

package snapshot

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
)

// recordingDB remembers the last statement the store sent, so a test can ask the database how it ran it.
type recordingDB struct {
	database
	sql  string
	args []any
}

func (r *recordingDB) Select(ctx context.Context, sql string, args []any, scan func(scanner) error) error {
	r.sql, r.args = sql, args
	return r.database.Select(ctx, sql, args, scan)
}

// seedSpread inserts, for each underlying, days days (spaced 1 to 3 days apart, so the rows span chunks) times
// perDay instruments, in one statement per database.
func seedSpread(t *testing.T, name string, unders []int, days, perDay int) {
	t.Helper()
	admin := connectAs(t, name, "")
	const ins = `INSERT INTO obs.option_eod (session_day, capture_id, instrument_id, underlying_id, generation, ` +
		`market_data_type, received_at, status, currency, snapshot_kind, underlying_ccy) ` +
		`SELECT ('2026-09-01'::date + d * (1 + u % 3))::date, gen_random_uuid(), u * 1000 + i, u, 1, 1, now(), 1, ` +
		`'USD', 'eod', 'USD' ` +
		`FROM unnest($1::int[]) AS u, generate_series(0, $2::int - 1) AS d, generate_series(0, $3::int - 1) AS i`
	ids := make([]int32, len(unders))
	for k, u := range unders {
		ids[k] = int32(u)
	}
	if _, err := admin.Exec(context.Background(), ins, ids, days, perDay); err != nil {
		t.Fatal(err)
	}
}

// createEodIndex adds the index of migrations/0111_read_indexes.sql that the test database lacks.
func createEodIndex(t *testing.T, name string) {
	t.Helper()
	admin := connectAs(t, name, "")
	if _, err := admin.Exec(context.Background(), `CREATE INDEX option_eod_underlying_day ON obs.option_eod (underlying_id, session_day)`); err != nil {
		t.Fatal(err)
	}
}

func openLatest(t *testing.T, name string) (*catalogStore, *recordingDB) {
	t.Helper()
	db, err := openDB(context.Background(), "option_eod_catalog", pgtest.ConnURL(t, name, "ot_ro_pages"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	rec := &recordingDB{database: db}
	return &catalogStore{db: rec}, rec
}

// covers: A2
func TestOptionEodLatestMatchesGroupByPG(t *testing.T) {
	name := newDatabase(t)
	createEodIndex(t, name)
	seedSpread(t, name, []int{3, 5, 8, 13, 21, 34}, 40, 1)
	c, _ := openLatest(t, name)
	admin := connectAs(t, name, "")

	for _, since := range []string{"", "2026-09-20", "2026-11-15", "2027-06-01"} {
		ref := `SELECT underlying_id, max(session_day)::text FROM obs.option_eod `
		var args []any
		if since != "" {
			ref += `WHERE session_day >= $1::date `
			args = []any{since}
		}
		ref += `GROUP BY underlying_id ORDER BY underlying_id`
		rows, err := admin.Query(context.Background(), ref, args...)
		if err != nil {
			t.Fatal(err)
		}
		want := []store.OptionEodLatest{}
		for rows.Next() {
			var id int64
			var day string
			if err := rows.Scan(&id, &day); err != nil {
				t.Fatal(err)
			}
			want = append(want, store.OptionEodLatest{UnderlyingID: id, SessionDay: contracts.Day(day)})
		}
		rows.Close()
		got, err := c.OptionEodLatest(context.Background(), contracts.Day(since))
		if err != nil {
			t.Fatalf("since %q: %v", since, err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("since %q: got %v, want %v", since, got, want)
		}
	}
}

// scannedRows sums the rows every scan node of the plan produced or discarded.
func scannedRows(n map[string]any) float64 {
	var total float64
	if typ, _ := n["Node Type"].(string); len(typ) >= 4 && typ[len(typ)-4:] == "Scan" {
		rows, _ := n["Actual Rows"].(float64)
		loops, _ := n["Actual Loops"].(float64)
		removed, _ := n["Rows Removed by Filter"].(float64)
		total += (rows + removed) * loops
	}
	if kids, ok := n["Plans"].([]any); ok {
		for _, k := range kids {
			if m, ok := k.(map[string]any); ok {
				total += scannedRows(m)
			}
		}
	}
	return total
}

// latestReads runs the statement OptionEodLatest sends under EXPLAIN ANALYZE and returns the rows its scans read.
func latestReads(ctx context.Context, t *testing.T, name string) float64 {
	t.Helper()
	c, rec := openLatest(t, name)
	if _, err := c.OptionEodLatest(ctx, ""); err != nil {
		t.Fatal(err)
	}
	admin := connectAs(t, name, "")
	for _, q := range []string{`ANALYZE obs.option_eod`, `SET enable_seqscan = off`} {
		if _, err := admin.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	var raw string
	if err := admin.QueryRow(ctx, fmt.Sprintf(`EXPLAIN (ANALYZE, FORMAT JSON) %s`, rec.sql), rec.args...).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var plan []struct{ Plan map[string]any }
	if err := json.Unmarshal([]byte(raw), &plan); err != nil || len(plan) == 0 {
		t.Fatalf("plan %q: %v", raw, err)
	}
	return scannedRows(plan[0].Plan)
}

// covers: A3
func TestOptionEodLatestReadsPerUnderlyingPG(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	name := newDatabase(t)
	createEodIndex(t, name)
	unders := []int{3, 5, 8, 13, 21, 34}
	seedSpread(t, name, unders, 10, 1)
	few := latestReads(ctx, t, name)
	// more rows per underlying and day: new instrument ids, same underlyings
	admin := connectAs(t, name, "")
	const more = `INSERT INTO obs.option_eod (session_day, capture_id, instrument_id, underlying_id, generation, ` +
		`market_data_type, received_at, status, currency, snapshot_kind, underlying_ccy) ` +
		`SELECT ('2026-09-01'::date + d * (1 + u % 3))::date, gen_random_uuid(), u * 1000 + i, u, 1, 1, now(), 1, ` +
		`'USD', 'eod', 'USD' ` +
		`FROM unnest($1::int[]) AS u, generate_series(0, 9) AS d, generate_series(1, 19) AS i`
	ids := make([]int32, len(unders))
	for k, u := range unders {
		ids[k] = int32(u)
	}
	if _, err := admin.Exec(ctx, more, ids); err != nil {
		t.Fatal(err)
	}
	many := latestReads(ctx, t, name)
	if many > few*1.5 {
		t.Fatalf("rows read grew with rows per underlying: %v at 1 row per day, %v at 20", few, many)
	}
}
