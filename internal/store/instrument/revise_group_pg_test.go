//go:build pg

package instrument

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/andrewrong/optdesk/internal/store/openquote"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
)

// groupDatabase has instruments 1 and 2 with current terms of strike 450 (valid from 2026-11-01) and 460, their
// ibkr_conid 100 and 101 and their osi identifiers.
func groupDatabase(t *testing.T) (string, *pgx.Conn) {
	t.Helper()
	name := newTermsDatabase(t)
	applyMigration(t, pgtest.ConnURL(t, name, ""), "0082_identifier_conid_recheck.sql")
	applyMigration(t, pgtest.ConnURL(t, name, ""), "0084_option_listing_reconcile.sql")
	owner := connectAs(t, name, "")
	ctx := context.Background()
	rows := []struct {
		id     int64
		strike string
		osi    string
		conid  string
	}{{1, "450", osiA450, "100"}, {2, "460", osiA460, "101"}}
	for _, r := range rows {
		if _, err := owner.Exec(ctx, `INSERT INTO master.option_terms (instrument_id, "right", strike, strike_currency, multiplier,
  expiration_date, exercise_style, settlement_type, valid_from) VALUES ($1, 'C', $2::numeric, 'USD', 100, '2026-12-18', 'american', 'physical', '2026-11-01T00:00:00Z')`,
			r.id, r.strike); err != nil {
			t.Fatal(err)
		}
		for _, id := range [][2]string{{"osi", r.osi}, {"ibkr_conid", r.conid}} {
			if _, err := owner.Exec(ctx, `INSERT INTO master.instrument_identifier (instrument_id, scheme, value, valid_from)
VALUES ($1, $2, $3, '2026-11-01T00:00:00Z')`, r.id, id[0], id[1]); err != nil {
				t.Fatal(err)
			}
		}
	}
	return name, owner
}

func openOf(t *testing.T, name string) openquote.OptionTermsReviser {
	t.Helper()
	rev, ok := openMaster(t, name).(openquote.OptionTermsReviser)
	if !ok {
		t.Fatal("the instrument store is not an OptionTermsReviser")
	}
	return rev
}

func openIdentifier(t *testing.T, c *pgx.Conn, id int64, scheme string) string {
	t.Helper()
	var v string
	if err := c.QueryRow(context.Background(), `SELECT value FROM master.instrument_identifier
WHERE instrument_id = $1 AND scheme = $2 AND valid_to IS NULL`, id, scheme).Scan(&v); err != nil {
		t.Fatalf("open %s of %d: %v", scheme, id, err)
	}
	return v
}

func TestReviseTermsRebindsOsiKeepsConid(t *testing.T) { // covers: A3
	name, owner := groupDatabase(t)
	rev := openOf(t, name)
	ctx := context.Background()
	got, err := rev.ReviseGroupTerms(ctx, []openquote.OptionTermsRevision{{InstrumentID: 1, Strike: "430", Multiplier: "100", Right: "C",
		Expiry: "2026-12-18", OSI: osiA430, Day: "2026-11-24", Reason: "terms changed"}})
	if err != nil || len(got) != 1 || got[0] != 1 {
		t.Fatalf("changed=%v err=%v", got, err)
	}
	if v := openIdentifier(t, owner, 1, "osi"); v != osiA430 {
		t.Fatalf("open osi %q, want %q", v, osiA430)
	}
	if v := openIdentifier(t, owner, 1, "ibkr_conid"); v != "100" {
		t.Fatalf("open conid %q, want 100 kept", v)
	}
	var closed int
	if err := owner.QueryRow(ctx, `SELECT count(*) FROM master.instrument_identifier WHERE instrument_id = 1 AND scheme = 'osi'
AND value = $1 AND valid_to IS NOT NULL`, osiA450).Scan(&closed); err != nil || closed != 1 {
		t.Fatalf("closed old osi rows = %d, %v", closed, err)
	}
	again, err := rev.ReviseGroupTerms(ctx, []openquote.OptionTermsRevision{{InstrumentID: 1, Strike: "430", Multiplier: "100", OSI: osiA430, Day: "2026-11-24", Reason: "r"}})
	if err != nil || len(again) != 0 {
		t.Fatalf("the same terms again: changed=%v err=%v", again, err)
	}
}

func TestReviseTermsLadderShiftOneTransaction(t *testing.T) { // covers: A4
	name, owner := groupDatabase(t)
	rev := openOf(t, name)
	ctx := context.Background()
	// 450 becomes 460 (the old osi of instrument 2) while 460 becomes 470
	got, err := rev.ReviseGroupTerms(ctx, []openquote.OptionTermsRevision{
		{InstrumentID: 1, Strike: "460", Multiplier: "100", Right: "C", Expiry: "2026-12-18", OSI: osiA460, Day: "2026-11-24", Reason: "shift"},
		{InstrumentID: 2, Strike: "470", Multiplier: "100", Right: "C", Expiry: "2026-12-18", OSI: osiA470, Day: "2026-11-24", Reason: "shift"},
	})
	if err != nil || len(got) != 2 {
		t.Fatalf("changed=%v err=%v", got, err)
	}
	if v := openIdentifier(t, owner, 1, "osi"); v != osiA460 {
		t.Fatalf("instrument 1 osi %q, want %q", v, osiA460)
	}
	if v := openIdentifier(t, owner, 2, "osi"); v != osiA470 {
		t.Fatalf("instrument 2 osi %q, want %q", v, osiA470)
	}
	for id, conid := range map[int64]string{1: "100", 2: "101"} {
		if v := openIdentifier(t, owner, id, "ibkr_conid"); v != conid {
			t.Fatalf("instrument %d conid %q, want %q", id, v, conid)
		}
	}
	// a group with an invalid revision is refused as a whole
	bad, err := rev.ReviseGroupTerms(ctx, []openquote.OptionTermsRevision{
		{InstrumentID: 1, Strike: "480", Multiplier: "100", OSI: osiA440, Day: "2026-11-24", Reason: "x"},
		{InstrumentID: 2, Strike: "490", Multiplier: "100", Day: "not-a-day", Reason: "x"},
	})
	if err == nil || len(bad) != 0 {
		t.Fatalf("changed=%v err=%v: want an error", bad, err)
	}
	if v := openIdentifier(t, owner, 1, "osi"); v != osiA460 {
		t.Fatalf("after the refused group instrument 1 osi is %q, want %q", v, osiA460)
	}
}

func exclusionFrom(t *testing.T, c *pgx.Conn, id int64) string {
	t.Helper()
	var from string
	if err := c.QueryRow(context.Background(), `SELECT from_session_day::text FROM master.option_capture_exclusion WHERE instrument_id = $1`, id).Scan(&from); err != nil {
		t.Fatalf("exclusion of %d: %v", id, err)
	}
	return from
}

func TestExclusionStartsAfterLastOldTermsSession(t *testing.T) { // covers: A5
	name, owner := groupDatabase(t)
	_, err := openOf(t, name).ReviseGroupTerms(context.Background(), []openquote.OptionTermsRevision{{InstrumentID: 1, Strike: "430", Multiplier: "100",
		OSI: osiA430, Day: "2026-12-05", ExclusionFrom: "2026-11-24", Reason: "terms changed"}})
	if err != nil {
		t.Fatal(err)
	}
	if from := exclusionFrom(t, owner, 1); from != "2026-11-24" {
		t.Fatalf("exclusion from %s, want the day the job named, not the detection day", from)
	}
}

func TestExclusionStartFallsBackToValidFrom(t *testing.T) { // covers: A5
	name, owner := groupDatabase(t)
	_, err := openOf(t, name).ReviseGroupTerms(context.Background(), []openquote.OptionTermsRevision{{InstrumentID: 1, Strike: "430", Multiplier: "100",
		OSI: osiA430, Day: "2026-12-05", Reason: "terms changed"}})
	if err != nil {
		t.Fatal(err)
	}
	if from := exclusionFrom(t, owner, 1); from != "2026-11-01" {
		t.Fatalf("exclusion from %s, want the valid_from day 2026-11-01 of the closed version", from)
	}
}
