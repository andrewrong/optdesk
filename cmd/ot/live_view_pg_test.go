//go:build pg

package main

import (
	"context"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/store/instrument"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
)

func migratedLiveDB(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	roles := pgtest.RolesForMigrations(t, migrationFiles(t)...)
	name := pgtest.NewDatabase(t, roles)
	migrateAll(ctx, t, name)
	return name
}

// seedLiveInstruments inserts a stock (id 1) with a conid and a ticker identifier, and options 100 to 102 with a conid.
func seedLiveInstruments(ctx context.Context, t *testing.T, name string) {
	t.Helper()
	c := pgtest.ConnAs(t, name)
	for _, q := range []string{
		`INSERT INTO master.instrument (instrument_id, instrument_type, name, currency, mic, calendar_id, status, price_increment, lot_size, recorded_at)
		 OVERRIDING SYSTEM VALUE VALUES
		 (9001, 'stock', 'AAPL', 'USD', 'XNAS', 'XNYS', 'active', 0.01, 1, now()),
		 (900100, 'option', 'AAPL 261218P00100000', 'USD', 'XCBO', 'XNYS', 'active', 0.01, 100, now()),
		 (900101, 'option', 'AAPL 261218P00101000', 'USD', 'XCBO', 'XNYS', 'active', 0.01, 100, now()),
		 (900102, 'option', 'AAPL 261218P00102000', 'USD', 'XCBO', 'XNYS', 'active', 0.01, 100, now())`,
		`INSERT INTO master.instrument_identifier (instrument_id, scheme, value, valid_from, valid_to) VALUES
		 (9001, 'ibkr_conid', '9265598', now(), NULL), (9001, 'ticker_exchange', 'ZZTEST.XNAS', now(), NULL),
		 (9001, 'ticker_exchange', 'ZZOLD.XNAS', now() - interval '1 day', now()), (900100, 'ibkr_conid', '99777', now(), NULL), (900101, 'ibkr_conid', '99778', now(), NULL), (900102, 'ibkr_conid', '99779', now(), NULL)`,
	} {
		if _, err := c.Exec(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
}

// covers: A1
func TestInstrumentSpecViewGrants(t *testing.T) {
	ctx := context.Background()
	name := migratedLiveDB(t)
	c, err := pgx.Connect(ctx, pgtest.ConnURL(t, name, "ot_ro_pages"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close(ctx) }()
	for _, q := range []string{`SELECT * FROM rd.instrument_spec_r1`, `SELECT * FROM rd.instrument_identifier_r1`} {
		if _, err := c.Exec(ctx, q); err != nil {
			t.Errorf("%s as ot_ro_pages: %v", q, err)
		}
	}
	for _, q := range []string{`SELECT 1 FROM master.instrument`, `SELECT 1 FROM master.instrument_identifier`} {
		if _, err := c.Exec(ctx, q); !isPermissionDenied(err) {
			t.Errorf("%s as ot_ro_pages: err %v, want permission denied", q, err)
		}
	}
}

// covers: A3
func TestInstrumentsFromViewsMatch(t *testing.T) {
	ctx := context.Background()
	name := migratedLiveDB(t)
	seedLiveInstruments(ctx, t, name)
	master, err := instrument.Open(ctx, pgtest.ConnURL(t, name, "ot_w_master"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = master.Close() }()
	view, err := instrument.OpenViewReader(ctx, pgtest.ConnURL(t, name, "ot_ro_pages"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = view.Close() }()
	ids := []int64{900100, 9001, 99}
	want, err := master.Instruments(ctx, ids)
	if err != nil || len(want) != 2 {
		t.Fatalf("master read %+v, %v", want, err)
	}
	got, err := view.Instruments(ctx, ids)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("view read %+v, %v; want %+v", got, err, want)
	}
}

// covers: A2
func TestLiveTargetsAsPagesRole(t *testing.T) {
	ctx := context.Background()
	name := migratedLiveDB(t)
	seedLiveInstruments(ctx, t, name)
	view, err := instrument.OpenViewReader(ctx, pgtest.ConnURL(t, name, "ot_ro_pages"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = view.Close() }()
	l, err := newLive(liveDeps{
		Clock: &liveClock{t: liveNoon}, Plan: livePlan{liveItems(9001, 3)}, Contracts: liveRefs{}, Insts: view,
		Dial: func(context.Context) (broker.Broker, error) { return &liveBroker{}, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	ms, err := liveMarkets()
	if err != nil {
		t.Fatal(err)
	}
	ts, err := l.marketTargets(ctx, ms[0], liveDay, []string{"AAPL"})
	if err != nil {
		t.Fatalf("targets as ot_ro_pages: %v", err)
	}
	if len(ts) == 0 {
		t.Fatal("no targets")
	}
}
