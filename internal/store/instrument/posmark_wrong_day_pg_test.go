//go:build pg

package instrument

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/andrewrong/optdesk/internal/store/pgtest"
)

const wrongDayFile = "0101_position_mark_wrong_day_fix.sql"

// US marks: session day 2026-11-20. A mark taken on 11-20 (New York) is right, one taken on 11-21 is a wrong-day mark.
const (
	usRight = "2026-11-20T15:00:00Z"
	usWrong = "2026-11-21T15:00:00Z"
	// JPY marks use Asia/Tokyo: 10:00Z is 19:00 on 11-20, 16:00Z is 01:00 on 11-21.
	jpRight = "2026-11-20T10:00:00Z"
	jpWrong = "2026-11-20T16:00:00Z"
)

// markRow is one account.position_mark row as the tests seed and read it.
type markRow struct {
	capture, alias, markedAt, day, currency, basis, status string
	conID                                                  int64
	attempt                                                int
	price, bid, ask, last, closePx                         *string
	mdt                                                    int
}

func s(v string) *string { return &v }

func wrongDayDB(t *testing.T) (string, *pgx.Conn) {
	t.Helper()
	name := newDatabase(t)
	c := connectAs(t, name, "")
	ctx := context.Background()
	for _, r := range []string{"ot_w_bar", "ot_w_posmark", "ot_w_account"} {
		q := fmt.Sprintf(`DO $$ BEGIN CREATE ROLE %s; EXCEPTION WHEN duplicate_object OR unique_violation THEN NULL; END $$`, r)
		if _, err := c.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"0021_bars.sql", "0041_price_bar_repair.sql", "0064_price_bar_source.sql",
		"0019_account.sql", "0026_position_mark.sql", "0055_option_conid_view.sql"} {
		applyMigration(t, pgtest.ConnURL(t, name, ""), f)
	}
	return name, c
}

func addMark(t *testing.T, c *pgx.Conn, m markRow) {
	t.Helper()
	if m.alias == "" {
		m.alias = "acct1"
	}
	if m.currency == "" {
		m.currency = "USD"
	}
	if m.basis == "" {
		m.basis = "last"
	}
	if m.status == "" {
		m.status = "ok"
	}
	_, err := c.Exec(context.Background(), `INSERT INTO account.position_mark (capture_id, alias, marked_at, session_day, con_id, attempt,
  currency, price, basis, bid, ask, last, close, market_data_type, status)
  VALUES ($1, $2, $3::timestamptz, $4::date, $5, $6, $7, $8::numeric, $9, $10::numeric, $11::numeric, $12::numeric, $13::numeric, $14, $15)`,
		m.capture, m.alias, m.markedAt, m.day, m.conID, m.attempt, m.currency, m.price, m.basis, m.bid, m.ask, m.last, m.closePx, m.mdt, m.status)
	if err != nil {
		t.Fatalf("seed mark %+v: %v", m, err)
	}
}

// snapshot returns every row of the table as text, by capture, con id and attempt.
func snapshot(t *testing.T, c *pgx.Conn) map[string]string {
	t.Helper()
	rows, err := c.Query(context.Background(), `SELECT capture_id || '/' || con_id || '/' || attempt, p::text FROM account.position_mark p`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			t.Fatal(err)
		}
		out[k] = v
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func runWrongDay(t *testing.T, name string) {
	t.Helper()
	applyMigration(t, pgtest.ConnURL(t, name, ""), wrongDayFile)
}

// corrected is the figures of one correction row.
type corrected struct {
	attempt              int
	alias, basis, status string
	day, currency        string
	price, bid, last     *string
	markedAt             time.Time
}

func readCorrection(t *testing.T, c *pgx.Conn, capture string, con int64, attempt int) corrected {
	t.Helper()
	var r corrected
	r.attempt = attempt
	err := c.QueryRow(context.Background(), `SELECT alias, basis, status, session_day::text, currency, price::text, bid::text, last::text, marked_at
FROM account.position_mark WHERE capture_id = $1 AND con_id = $2 AND attempt = $3`, capture, con, attempt).
		Scan(&r.alias, &r.basis, &r.status, &r.day, &r.currency, &r.price, &r.bid, &r.last, &r.markedAt)
	if err != nil {
		t.Fatalf("read correction %s/%d/%d: %v", capture, con, attempt, err)
	}
	return r
}

func eq(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func TestPositionMarkWrongDayCorrection(t *testing.T) { // covers: A1
	name, c := wrongDayDB(t)
	for _, m := range []markRow{
		// wrong highest attempt, a right attempt below it: one correction, attempt 3.
		{capture: "c1", conID: 1, attempt: 1, markedAt: usRight, day: "2026-11-20", price: s("10")},
		{capture: "c1", conID: 1, attempt: 2, markedAt: usWrong, day: "2026-11-20", price: s("11")},
		// right highest attempt above a wrong one: nothing.
		{capture: "c2", conID: 2, attempt: 1, markedAt: usWrong, day: "2026-11-20", price: s("12")},
		{capture: "c2", conID: 2, attempt: 2, markedAt: usRight, day: "2026-11-20", price: s("13")},
		// wrong, but the session day is outside 2026-11-10 to 2026-12-11.
		{capture: "c3", conID: 3, attempt: 1, markedAt: "2026-11-06T15:00:00Z", day: "2026-11-05", price: s("14")},
		{capture: "c4", conID: 4, attempt: 1, markedAt: "2026-12-13T15:00:00Z", day: "2026-12-12", price: s("15")},
		// JPY uses Tokyo: right at 10:00Z, wrong at 16:00Z (while 16:00Z is still 11-20 in New York).
		{capture: "c5", conID: 5, attempt: 1, markedAt: jpRight, day: "2026-11-20", currency: "JPY", price: s("2000")},
		{capture: "c6", conID: 6, attempt: 1, markedAt: jpWrong, day: "2026-11-20", currency: "JPY", price: s("2100")},
		// the window edges are in.
		{capture: "c7", conID: 7, attempt: 1, markedAt: "2026-11-11T15:00:00Z", day: "2026-11-10", price: s("16")},
		{capture: "c8", conID: 8, attempt: 1, markedAt: "2026-12-12T15:00:00Z", day: "2026-12-11", price: s("17")},
	} {
		addMark(t, c, m)
	}
	before := snapshot(t, c)
	start := time.Now().Add(-time.Minute)
	runWrongDay(t, name)
	after := snapshot(t, c)

	for k, v := range before {
		if after[k] != v {
			t.Errorf("existing row %s changed or removed: %q -> %q", k, v, after[k])
		}
	}
	added := map[string]bool{}
	for k := range after {
		if _, ok := before[k]; !ok {
			added[k] = true
		}
	}
	want := []string{"c1/1/3", "c6/6/2", "c7/7/2", "c8/8/2"}
	if len(added) != len(want) {
		t.Errorf("added rows %v, want %v", added, want)
	}
	for _, k := range want {
		if !added[k] {
			t.Errorf("missing correction %s (added %v)", k, added)
		}
	}
	r := readCorrection(t, c, "c6", 6, 2)
	if r.alias != "acct1" || r.day != "2026-11-20" || r.currency != "JPY" {
		t.Errorf("c6 correction did not copy alias, session day and currency: %+v", r)
	}
	if r.markedAt.Before(start) {
		t.Errorf("c6 correction marked_at %v is not the migration time", r.markedAt)
	}
}

func seedSameDay(t *testing.T, c *pgx.Conn) {
	t.Helper()
	// the wrong mark to be corrected, in capture cA.
	addMark(t, c, markRow{capture: "cA", conID: 10, attempt: 1, markedAt: usWrong, day: "2026-11-20", price: s("999")})
	// the same account, contract and day recorded on its own day in capture cB: attempt 1 and a higher attempt 2.
	addMark(t, c, markRow{capture: "cB", conID: 10, attempt: 1, markedAt: usRight, day: "2026-11-20", price: s("100"), basis: "mid",
		bid: s("99"), ask: s("101"), status: "partial"})
	addMark(t, c, markRow{capture: "cB", conID: 10, attempt: 2, markedAt: "2026-11-20T16:00:00Z", day: "2026-11-20", price: s("101.5"), basis: "last",
		last: s("101.5"), closePx: s("100.5"), mdt: 3, status: "ok"})
	// another account on the same contract and day must not be copied.
	addMark(t, c, markRow{capture: "cZ", alias: "acct2", conID: 10, attempt: 1, markedAt: usRight, day: "2026-11-20", price: s("55")})
}

func TestPositionMarkWrongDayCorrectionCopiesSameDay(t *testing.T) { // covers: A2
	name, c := wrongDayDB(t)
	seedSameDay(t, c)
	runWrongDay(t, name)
	r := readCorrection(t, c, "cA", 10, 2)
	if r.price == nil || *r.price != "101.5" || r.basis != "last" || r.status != "ok" || r.last == nil || *r.last != "101.5" {
		t.Errorf("correction did not copy the highest same-day attempt: %+v", r)
	}
	var close_ *string
	var mdt int
	if err := c.QueryRow(context.Background(), `SELECT close::text, market_data_type FROM account.position_mark
WHERE capture_id = 'cA' AND con_id = 10 AND attempt = 2`).Scan(&close_, &mdt); err != nil {
		t.Fatal(err)
	}
	if !eq(close_, s("100.5")) || mdt != 3 {
		t.Errorf("close %v, market_data_type %d, want 100.5 and 3", close_, mdt)
	}
}

func TestPositionMarkWrongDayCorrectionFromClose(t *testing.T) { // covers: A3
	name, c := wrongDayDB(t)
	ctx := context.Background()
	opt := func(conid, osi string, bid, ask, last *string) {
		id := addInstrument(t, c, "option", osi, osi)
		if _, err := c.Exec(ctx, `INSERT INTO master.instrument_identifier (instrument_id, scheme, value, valid_from)
VALUES ($1, 'ibkr_conid', $2, '2026-10-01T00:00:00Z')`, id, conid); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Exec(ctx, `INSERT INTO obs.option_eod (session_day, capture_id, instrument_id, underlying_id, generation, market_data_type,
  received_at, status, currency, snapshot_kind, underlying_ccy, bid, ask, last)
  VALUES ('2026-11-20', gen_random_uuid(), $1, $1, 1, 1, '2026-11-20T21:00:00Z', 1, 'USD', 'eod', 'USD', $2::numeric, $3::numeric, $4::numeric)`,
			id, bid, ask, last); err != nil {
			t.Fatal(err)
		}
	}
	opt("501", "OPT501", s("1.00"), s("2.00"), s("1.8"))
	opt("502", "OPT502", nil, nil, s("3.25"))

	stock := addInstrument(t, c, "stock", "AAA", "AAA")
	if _, err := c.Exec(ctx, `INSERT INTO master.instrument_identifier (instrument_id, scheme, value, valid_from)
VALUES ($1, 'ibkr_conid', '600', '2026-10-01T00:00:00Z')`, stock); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Exec(ctx, `INSERT INTO settings.underlying (name_key, symbol, market, kind, exchange, currency, con_id, status)
VALUES ('US:AAA', 'AAA', 'US', 'stock', 'NASDAQ', 'USD', 600, 'active')`); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Exec(ctx, `INSERT INTO obs.price_bar (instrument_id, session_day, basis, adjust_epoch, open, high, low, close, volume,
  currency, source, received_at) VALUES ($1, '2026-11-20', 'trades', 1, 50, 51, 49, 50.25, 1000, 'USD', 'ibkr', now())`, stock); err != nil {
		t.Fatal(err)
	}
	for i, con := range []int64{501, 502, 600, 700} {
		addMark(t, c, markRow{capture: fmt.Sprintf("k%d", i), conID: con, attempt: 1, markedAt: usWrong, day: "2026-11-20", price: s("999")})
	}
	runWrongDay(t, name)
	for _, w := range []struct {
		capture string
		con     int64
		price   *string
		basis   string
		status  string
	}{
		{"k0", 501, s("1.5"), "close", "ok"},
		{"k1", 502, s("3.25"), "close", "ok"},
		{"k2", 600, s("50.25"), "close", "ok"},
		{"k3", 700, nil, "none", "no_data"},
	} {
		r := readCorrection(t, c, w.capture, w.con, 2)
		if !eq(r.price, w.price) && !(r.price != nil && w.price != nil && sameNumber(t, c, *r.price, *w.price)) {
			t.Errorf("con %d: price %v, want %v", w.con, deref(r.price), deref(w.price))
		}
		if r.basis != w.basis || r.status != w.status {
			t.Errorf("con %d: basis %s status %s, want %s %s", w.con, r.basis, r.status, w.basis, w.status)
		}
	}
}

func optStr(p *string) string {
	if p == nil {
		return "<null>"
	}
	return *p
}

func sameNumber(t *testing.T, c *pgx.Conn, a, b string) bool {
	t.Helper()
	var ok bool
	if err := c.QueryRow(context.Background(), `SELECT $1::numeric = $2::numeric`, a, b).Scan(&ok); err != nil {
		t.Fatal(err)
	}
	return ok
}

func TestPositionMarkWrongDayCorrectionIdempotent(t *testing.T) { // covers: A4
	name, c := wrongDayDB(t)
	seedSameDay(t, c)
	addMark(t, c, markRow{capture: "cN", conID: 20, attempt: 1, markedAt: usWrong, day: "2026-11-20", price: s("5")})
	runWrongDay(t, name)
	first := snapshot(t, c)
	if len(first) != 7 {
		t.Fatalf("first run left %d rows, want 7 (5 seeded + 2 corrections)", len(first))
	}
	runWrongDay(t, name)
	second := snapshot(t, c)
	if len(second) != len(first) {
		t.Errorf("second run changed the row count from %d to %d", len(first), len(second))
	}
	for k, v := range first {
		if second[k] != v {
			t.Errorf("row %s changed on the second run", k)
		}
	}
}
