//go:build pg

package snapshot

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/store/pgtest"
)

// newMaskDatabase is newDatabase plus the migration that masks repeated end-of-day quotes in the rd views.
func newMaskDatabase(t *testing.T) string {
	t.Helper()
	name := newDatabase(t)
	applyMigration(t, pgtest.ConnURL(t, name, ""), "0109_option_eod_mask_repeated.sql")
	return name
}

// eodInsert inserts one option_eod row of instrument inst on 2026-11-06 with the given received_at and event_ts
// (SQL literals), a full quote and open interest 4006.
func eodInsert(t *testing.T, name string, capture string, inst int, received, event string) {
	t.Helper()
	_, err := connectAs(t, name, "").Exec(context.Background(), `INSERT INTO obs.option_eod (session_day, capture_id, instrument_id,
 underlying_id, generation, market_data_type, received_at, event_ts, status, currency, snapshot_kind, bid, ask, bid_size,
 ask_size, last, volume, open_interest, underlying_price, underlying_ccy, iv_bid_decimal, iv_mid_decimal, iv_ask_decimal,
 iv_decimal, delta, gamma, theta_per_calendar_day, vega_per_vol_point)
 VALUES ('2026-11-06', $1::uuid, $2, 8, 1, 1, $3::timestamptz, NULLIF($4, '')::timestamptz, 1, 'USD', 'session', 23.1, 23.8, 404, 162,
 23.5, 81, 4006, 714.22, 'USD', 0.2, 0.21, 0.22, 0.21, 0.4, 0.03, -0.08, 0.11)`, capture, inst, received, event)
	if err != nil {
		t.Fatal(err)
	}
}

// maskedRow is the quote columns of a view row that the rule masks, plus status and open_interest.
type maskedRow struct {
	status                                       int
	open                                         *string
	quote, ivs, greeks, sizes, last, volume, bid *string
}

const maskedCols = `status, open_interest::text,
 concat_ws('|', bid, ask)::text, concat_ws('|', iv_bid_decimal, iv_mid_decimal, iv_ask_decimal, iv_decimal)::text,
 concat_ws('|', delta, gamma, theta_per_calendar_day, vega_per_vol_point)::text,
 concat_ws('|', bid_size, ask_size)::text, last::text, volume::text, bid::text`

func readView(t *testing.T, name, view string, inst int) maskedRow {
	t.Helper()
	var r maskedRow
	err := connectAs(t, name, "ot_ro_pages").QueryRow(context.Background(), `SELECT `+maskedCols+` FROM rd.`+view+
		` WHERE instrument_id = $1 AND session_day = '2026-11-06'`, inst).
		Scan(&r.status, &r.open, &r.quote, &r.ivs, &r.greeks, &r.sizes, &r.last, &r.volume, &r.bid)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func wantMasked(t *testing.T, r maskedRow) {
	t.Helper()
	if r.status != 2 {
		t.Errorf("status %d, want 2", r.status)
	}
	for n, v := range map[string]*string{"quote": r.quote, "ivs": r.ivs, "greeks": r.greeks, "sizes": r.sizes} {
		if v != nil && *v != "" {
			t.Errorf("%s %q, want NULL", n, *v)
		}
	}
	if r.last != nil || r.volume != nil || r.bid != nil {
		t.Errorf("last/volume/bid not NULL: %v %v %v", r.last, r.volume, r.bid)
	}
	if r.open == nil || *r.open != "4006" {
		t.Errorf("open_interest %v, want 4006", r.open)
	}
}

func wantUntouched(t *testing.T, r maskedRow) {
	t.Helper()
	if r.status != 1 || r.bid == nil || *r.bid != "23.1" || r.last == nil || *r.last != "23.5" ||
		r.volume == nil || *r.volume != "81" || r.open == nil || *r.open != "4006" {
		t.Errorf("row changed: status %d bid %v last %v volume %v open %v", r.status, r.bid, r.last, r.volume, r.open)
	}
	if r.greeks == nil || *r.greeks != "0.4|0.03|-0.08|0.11" || r.ivs == nil || *r.ivs != "0.2|0.21|0.22|0.21" {
		t.Errorf("greeks/ivs changed: %v %v", r.greeks, r.ivs)
	}
}

// Real shape of the sample: received 02:36 the next day, quote event 22:59 the evening before (3h37m later).
func TestRepeatedEodQuoteIsMasked(t *testing.T) {
	t.Parallel()
	// covers: A1
	name := newMaskDatabase(t)
	eodInsert(t, name, capA, 9, "2026-11-07 02:36:36.394514+08", "2026-11-06 22:59:23.468519+08")
	wantMasked(t, readView(t, name, "option_eod_r1", 9))
}

func TestFreshEodQuotePassesThrough(t *testing.T) {
	t.Parallel()
	// covers: A2
	name := newMaskDatabase(t)
	eodInsert(t, name, capA, 9, "2026-11-06 22:10:00+00", "2026-11-06 22:00:00+00")  // exactly 10 minutes
	eodInsert(t, name, capA, 10, "2026-11-06 22:00:00+00", "2026-11-06 22:05:00+00") // event after receipt
	eodInsert(t, name, capA, 11, "2026-11-07 02:36:00+00", "")                       // no event_ts
	for _, inst := range []int{9, 10, 11} {
		wantUntouched(t, readView(t, name, "option_eod_r1", inst))
	}
}

func dayInsert(t *testing.T, name string, inst int, source, received string) {
	t.Helper()
	_, err := connectAs(t, name, "").Exec(context.Background(), `INSERT INTO obs.option_day (instrument_id, session_day,
 underlying_id, source, received_at, status, currency, bid, ask, bid_size, ask_size, last, volume, underlying_price,
 underlying_ccy, iv_bid_decimal, iv_mid_decimal, iv_ask_decimal, iv_decimal, delta, gamma, theta_per_calendar_day,
 vega_per_vol_point, open_interest)
 VALUES ($1, '2026-11-06', 8, $2, $3::timestamptz, 1, 'USD', 23.1, 23.8, 404, 162, 23.5, 81, 714.22, 'USD', 0.2, 0.21,
 0.22, 0.21, 0.4, 0.03, -0.08, 0.11, 4006)`, inst, source, received)
	if err != nil {
		t.Fatal(err)
	}
}

func TestOptionDayMasksRepeatedEod(t *testing.T) {
	t.Parallel()
	// covers: A3
	name := newMaskDatabase(t)
	// 9: stale eod row; two captures with the same received_at must not duplicate the day row.
	eodInsert(t, name, capA, 9, "2026-11-07 02:36:36+08", "2026-11-06 22:59:23+08")
	eodInsert(t, name, capB, 9, "2026-11-07 02:36:36+08", "2026-11-06 22:59:23+08")
	dayInsert(t, name, 9, "option_eod", "2026-11-07 02:36:36+08")
	// 10: fresh eod row; 11: stale-looking eod row of another received_at; 12: option_open source, same received_at.
	eodInsert(t, name, capA, 10, "2026-11-06 22:10:00+00", "2026-11-06 22:00:00+00")
	dayInsert(t, name, 10, "option_eod", "2026-11-06 22:10:00+00")
	eodInsert(t, name, capA, 11, "2026-11-07 02:36:36+08", "2026-11-06 22:59:23+08")
	dayInsert(t, name, 11, "option_eod", "2026-11-06 22:00:00+00")
	eodInsert(t, name, capA, 12, "2026-11-07 02:36:36+08", "2026-11-06 22:59:23+08")
	dayInsert(t, name, 12, "option_open", "2026-11-07 02:36:36+08")

	wantMasked(t, readView(t, name, "option_day_r1", 9))
	for _, inst := range []int{10, 11, 12} {
		wantUntouched(t, readView(t, name, "option_day_r1", inst))
	}
	var n int
	if err := connectAs(t, name, "ot_ro_pages").QueryRow(context.Background(),
		`SELECT count(*) FROM rd.option_day_r1 WHERE instrument_id = 9`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("rows of instrument 9: %d, %v", n, err)
	}
}
