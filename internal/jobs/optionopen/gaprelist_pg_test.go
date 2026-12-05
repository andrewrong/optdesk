//go:build pg

package optionopen

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/instrument"
	"github.com/andrewrong/optdesk/internal/store/optionopenpg"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
)

// gapPGDatabase makes a throwaway database with the master schema (instrument, identifier, option terms, option
// contract, underlying) the open gap relist writes, and returns its name.
func gapPGDatabase(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, pgtest.ConnURL(t, os.Getenv("PGDATABASE"), ""))
	require.NoError(t, err)
	_, err = admin.Exec(ctx, `SELECT pg_advisory_lock(54)`)
	require.NoError(t, err)
	roles := []string{"ot_owner", "ot_runner", "ot_w_series_fred", "ot_ro_pages", "ot_loader", "ot_w_option_eod",
		"ot_w_quote_snapshot", "ot_w_master", "ot_w_option_open", "ot_w_settings", "ot_w_underlying_resolve"}
	for _, r := range roles {
		var have bool
		require.NoError(t, admin.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = $1)`, r).Scan(&have))
		verb := "ALTER"
		if !have {
			verb = "CREATE"
		}
		_, err = admin.Exec(ctx, verb+" ROLE "+r+" LOGIN PASSWORD '"+pgtest.RolePassword+"'")
		require.NoError(t, err)
	}
	suffix := make([]byte, 6)
	_, err = rand.Read(suffix)
	require.NoError(t, err)
	name := "gaprelist_" + hex.EncodeToString(suffix)
	_, err = admin.Exec(ctx, `CREATE DATABASE "`+name+`"`)
	require.NoError(t, err)
	t.Cleanup(func() {
		defer func() { _ = admin.Close(ctx) }()
		_, derr := admin.Exec(ctx, `DROP DATABASE IF EXISTS "`+name+`" WITH (FORCE)`)
		require.NoError(t, derr)
	})
	own, err := pgx.Connect(ctx, pgtest.ConnURL(t, name, ""))
	require.NoError(t, err)
	t.Cleanup(func() { _ = own.Close(ctx) })
	_, err = own.Exec(ctx, `CREATE EXTENSION IF NOT EXISTS timescaledb`)
	require.NoError(t, err)
	for _, f := range []string{"0001_master_session_day.sql", "0002_series.sql", "0003_ops_ledger.sql", "0004_session_day_grant.sql",
		"0005_session_day_loader.sql", "0006_option_eod.sql", "0007_quote_snapshot.sql", "0008_master_instrument.sql",
		"0009_master_option_terms.sql", "0010_instrument_names_view.sql", "0011_option_terms_writer.sql",
		"0032_option_contract.sql", "0033_underlying.sql", "0044_instrument_company.sql", "0082_identifier_conid_recheck.sql",
		"0084_option_listing_reconcile.sql"} {
		raw, rerr := os.ReadFile("../../../migrations/" + f)
		require.NoError(t, rerr)
		up, _, _ := strings.Cut(string(raw), "-- +goose Down")
		_, err = own.Exec(ctx, strings.Replace(up, "-- +goose Up", "", 1))
		require.NoError(t, err, f)
		if f == "0001_master_session_day.sql" {
			_, err = own.Exec(ctx, `ALTER SCHEMA master OWNER TO ot_owner`)
			require.NoError(t, err)
		}
	}
	for _, r := range roles {
		_, err = admin.Exec(ctx, `GRANT CONNECT ON DATABASE "`+name+`" TO `+r)
		require.NoError(t, err)
	}
	return name
}

func TestOpenGapRelistWritesContractsPG(t *testing.T) {
	// covers: A6
	name := gapPGDatabase(t)
	ctx := context.Background()
	inst, err := instrument.Open(ctx, pgtest.ConnURL(t, name, "ot_w_master"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = inst.Close() })
	opts, err := optionopenpg.Open(ctx, pgtest.ConnURL(t, name, "ot_w_option_open"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = opts.Close() })

	uid, err := inst.ResolveInstrument(ctx, store.Identifier{Scheme: "ibkr_conid", Value: "756733"},
		store.InstrumentSpec{Type: "stock", Name: "S1", Currency: "USD", MIC: "XNYS", CalendarID: "XNYS", Status: "active",
			PriceIncrement: "0.01", LotSize: "1"}, nil)
	require.NoError(t, err)

	lister := &gapListBroker{fakeBroker: newFake(90)}
	g := newGapRelister(newConidFiller(lister, inst, opts), nil, nil)
	require.NotNil(t, g)
	ts := []Target{{Symbol: "S1", Currency: "USD", Under: broker.Contract{SecType: "STK", Symbol: "S1"}}}
	ts[0].Item.UnderlyingID = int(uid)
	s := gapSide{expiry: "2026-12-18", class: "S1", right: "P", lo: 80, hi: 85}
	got, err := lister.ListContracts(ctx, ts[0].Under, s.expiry, s.right, s.class)
	require.NoError(t, err)

	own, err := pgx.Connect(ctx, pgtest.ConnURL(t, name, ""))
	require.NoError(t, err)
	t.Cleanup(func() { _ = own.Close(ctx) })
	count := func(q string) int {
		var n int
		require.NoError(t, own.QueryRow(ctx, q).Scan(&n))
		return n
	}
	// The listing has the strikes 78 to 84; the band is 80 to 85, so 80 to 84 are new.
	for run := 0; run < 2; run++ { // the second run is the same relist again: nothing is duplicated
		fresh := g.store(ctx, ts, s, got, map[int64]int64{})
		require.Len(t, fresh, 5)
		require.Equal(t, 5, count(`SELECT count(*) FROM master.option_contract WHERE underlying_id = `+strconv.FormatInt(uid, 10)), "run %d", run)
		require.Equal(t, 5, count(`SELECT count(*) FROM master.instrument_identifier WHERE scheme = 'ibkr_conid' AND valid_to IS NULL AND value <> '756733'`), "run %d", run)
		require.Equal(t, 5, count(`SELECT count(*) FROM master.option_terms WHERE valid_to IS NULL`), "run %d", run)
	}
}
