//go:build pg

package optioneod

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/andrewrong/optdesk/internal/store/pgtest"
	"github.com/andrewrong/optdesk/internal/store/snapshot"
)

// bracketDatabase makes a throwaway database with the option_eod tables and a master.instrument stub holding ids.
func bracketDatabase(t *testing.T, ids []int64) string {
	t.Helper()
	pgtest.RequireTimescale(t)
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, pgtest.ConnURL(t, os.Getenv("PGDATABASE"), ""))
	if err != nil {
		t.Fatalf("connect admin: %v", err)
	}
	if _, err := admin.Exec(ctx, `SELECT pg_advisory_lock(54)`); err != nil {
		t.Fatal(err)
	}
	for _, r := range []string{"ot_owner", "ot_runner", "ot_w_series_fred", "ot_ro_pages", "ot_w_option_eod", "ot_w_option_open"} {
		if _, err := admin.Exec(ctx, "ALTER ROLE "+r+" LOGIN PASSWORD '"+pgtest.RolePassword+"'"); err != nil {
			if _, err := admin.Exec(ctx, "CREATE ROLE "+r+" LOGIN PASSWORD '"+pgtest.RolePassword+"'"); err != nil {
				t.Fatalf("role %s: %v", r, err)
			}
		}
	}
	suffix := make([]byte, 6)
	if _, err := rand.Read(suffix); err != nil {
		t.Fatal(err)
	}
	name := "jp_bracket_" + hex.EncodeToString(suffix)
	if _, err := admin.Exec(ctx, `CREATE DATABASE "`+name+`"`); err != nil {
		_ = admin.Close(ctx)
		t.Fatalf("create database: %v", err)
	}
	t.Cleanup(func() {
		defer func() { _ = admin.Close(ctx) }()
		if _, err := admin.Exec(ctx, `DROP DATABASE IF EXISTS "`+name+`" WITH (FORCE)`); err != nil {
			t.Errorf("drop database %s: %v", name, err)
		}
	})
	c := pgtest.ConnAs(t, name)
	if _, err := c.Exec(ctx, `CREATE EXTENSION IF NOT EXISTS timescaledb`); err != nil {
		t.Fatalf("create extension: %v", err)
	}
	apply := func(file string) {
		raw, err := os.ReadFile("../../../migrations/" + file)
		if err != nil {
			t.Fatal(err)
		}
		up, _, _ := strings.Cut(string(raw), "-- +goose Down")
		if _, err := c.Exec(ctx, strings.Replace(up, "-- +goose Up", "", 1)); err != nil {
			t.Fatalf("apply %s: %v", file, err)
		}
	}
	for _, f := range []string{"0002_series.sql", "0003_ops_ledger.sql", "0006_option_eod.sql"} {
		apply(f)
	}
	if _, err := c.Exec(ctx, `CREATE SCHEMA master; CREATE TABLE master.instrument (instrument_id bigint PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if _, err := c.Exec(ctx, `INSERT INTO master.instrument VALUES ($1) ON CONFLICT DO NOTHING`, id); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"0029_option_open.sql", "0047_option_captures.sql", "0049_option_day_select.sql"} {
		apply(f)
	}
	for _, r := range []string{"ot_runner", "ot_ro_pages", "ot_w_option_eod"} {
		if _, err := admin.Exec(ctx, `GRANT CONNECT ON DATABASE "`+name+`" TO `+r); err != nil {
			t.Fatal(err)
		}
	}
	return name
}

// covers: A4
func TestJpOptionEodStoresNearExpiry(t *testing.T) {
	t.Parallel()
	// 7 days (below min_dte 14) and 35 days out: both bracket expiries must be stored and read back.
	chain := stockChainOf("1111", []string{"20261116", "20261214", "20270320"}, []string{"3000", "3010"})
	r := newStockRig(t, stockWatch(), chain)
	if res := r.run(jpDay, stockKey1); res.Err != nil || res.Returned == 0 {
		t.Fatalf("result %+v", res)
	}
	rows := r.w.all()
	var ids []int64
	for _, row := range rows {
		ids = append(ids, int64(row.InstrumentID), int64(row.UnderlyingID))
	}
	name := bracketDatabase(t, ids)
	ctx := context.Background()
	w, err := snapshot.OpenOptionEod(ctx, pgtest.ConnURL(t, name, "ot_w_option_eod"))
	if err != nil {
		t.Fatal(err)
	}
	if err := w.InsertOptionEod(ctx, rows); err != nil {
		t.Fatal(err)
	}
	rd, err := snapshot.OpenOptionEod(ctx, pgtest.ConnURL(t, name, "ot_runner"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := rd.OptionEod(ctx, int64(rows[0].UnderlyingID), "2000-01-01", "2100-01-01")
	if err != nil {
		t.Fatal(err)
	}
	stored := map[int]bool{}
	for _, g := range got {
		stored[g.InstrumentID] = true
	}
	want := map[string]bool{}
	for _, row := range rows {
		if row.UnderlyingID != rows[0].UnderlyingID {
			continue
		}
		if !stored[row.InstrumentID] {
			t.Fatalf("row of instrument %d not read back", row.InstrumentID)
		}
		want[fmt.Sprint(row.InstrumentID)] = true
	}
	if len(want) < 8 { // 2 expiries x 2 strikes x (call, put)
		t.Fatalf("only %d instruments for the near and far expiry", len(want))
	}
}
