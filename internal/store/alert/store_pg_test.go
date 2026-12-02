//go:build pg

package alert

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/store/pgtest"

	"github.com/jackc/pgx/v5"
)

var nonIdent = regexp.MustCompile(`[^a-z0-9]+`)

// newDatabase makes a throwaway database with the roles and migration 0015, dropped in t.Cleanup.
func newDatabase(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, pgtest.ConnURL(t, os.Getenv("PGDATABASE"), ""))
	if err != nil {
		t.Fatalf("connect admin: %v", err)
	}
	if _, err := admin.Exec(ctx, `SELECT pg_advisory_lock(54)`); err != nil {
		t.Fatal(err)
	}
	for _, r := range []string{"ot_owner", "ot_w_alerts"} {
		var have bool
		if err := admin.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = $1)`, r).Scan(&have); err != nil {
			t.Fatal(err)
		}
		if !have {
			if _, err := admin.Exec(ctx, "CREATE ROLE "+r+" LOGIN PASSWORD '"+pgtest.RolePassword+"'"); err != nil {
				t.Fatalf("create role %s: %v", r, err)
			}
		}
	}
	_, _ = admin.Exec(ctx, `SELECT pg_advisory_unlock(54)`)
	suffix := make([]byte, 6)
	if _, err := rand.Read(suffix); err != nil {
		t.Fatal(err)
	}
	name := nonIdent.ReplaceAllString(strings.ToLower(t.Name()), "_")
	if len(name) > 40 {
		name = name[:40]
	}
	name += "_" + hex.EncodeToString(suffix)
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
	raw, err := os.ReadFile("../../../migrations/0015_alerts.sql")
	if err != nil {
		t.Fatal(err)
	}
	up, _, _ := strings.Cut(string(raw), "-- +goose Down")
	c, err := pgx.Connect(ctx, pgtest.ConnURL(t, name, ""))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close(ctx) }()
	if _, err := c.Exec(ctx, strings.Replace(up, "-- +goose Up", "", 1)); err != nil {
		t.Fatalf("apply 0015: %v", err)
	}
	if _, err := admin.Exec(ctx, `GRANT CONNECT ON DATABASE "`+name+`" TO ot_w_alerts`); err != nil {
		t.Fatal(err)
	}
	return name
}

func TestMarkSentIdempotent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	name := newDatabase(t)
	st, err := Open(ctx, pgtest.ConnURL(t, name, "ot_w_alerts"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	if err := st.MarkSent(ctx, "vix_high", "2026-11-05"); err != nil {
		t.Fatal(err)
	}
	admin := pgtest.ConnAs(t, name)
	var first string
	if err := admin.QueryRow(ctx, `SELECT sent_at::text FROM alerts.sent`).Scan(&first); err != nil {
		t.Fatal(err)
	}
	if err := st.MarkSent(ctx, "vix_high", "2026-11-05"); err != nil {
		t.Fatalf("second mark: %v", err)
	}
	var n int
	var second string
	if err := admin.QueryRow(ctx, `SELECT count(*), min(sent_at::text) FROM alerts.sent`).Scan(&n, &second); err != nil {
		t.Fatal(err)
	}
	if n != 1 || second != first {
		t.Errorf("rows = %d, sent_at %s then %s; a second mark must change nothing", n, first, second)
	}
	if err := st.MarkSent(ctx, "vix_high", "2026-11-06"); err != nil {
		t.Fatal(err)
	}
	got, err := st.SentSince(ctx, "2026-11-06")
	if err != nil || len(got) != 1 || got[0].Day != "2026-11-06" || got[0].RuleID != "vix_high" {
		t.Errorf("since = %v, %v", got, err)
	}
}
