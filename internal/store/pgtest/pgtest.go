// Package pgtest is the test kit the store packages' pg-tagged tests share: the connection URL of the TimescaleDB
// server the libpq environment names, and an administrator connection to one database on it.
//
// The embedded Postgres used when PGHOST is unset is pinned to major version 15 (production runs 15.x, CI uses
// timescaledb pg15). OPTDESK_PG_BINARIES, when set, must hold 15.x binaries: a directory of another major is
// rejected with an error naming the expected and the found major. PGHOST selects an external server instead.
//
// pgtest records that it started the embedded server itself (set after a successful start, cleared by StopEmbedded).
// StartEmbedded sets PGHOST for the libpq clients, so PGHOST alone cannot tell the embedded server from an external
// one: RequireTimescale (and so the timescaledb migration path of NewDatabase) treats the server as embedded, and skips,
// when PGHOST is unset or when pgtest started the server. An external PGHOST with no embedded start still runs.
//
// The embedded server is TCP-only: it listens on 127.0.0.1 with unix_socket_directories empty, so it writes nothing
// under /tmp (foreman's sandbox only lets the runtime directory and TMPDIR be written).
package pgtest

import (
	"context"
	"net"
	"net/url"
	"os"
	"strconv"
	"testing"

	"github.com/jackc/pgx/v5"
)

// RolePassword is the password the tests give every role they create; it is only ever used on throwaway databases.
const RolePassword = "pg-test-only"

// ConnURL builds the URL of database dbname on the server the libpq variables (PGHOST, PGPORT, PGUSER, PGPASSWORD,
// PGSSLMODE, ...) name; pgx reads them itself. user "" is the administrator, any other user logs in with RolePassword.
// PGSSLMODE is passed on as it is; without it the mode is prefer when pgx found TLS settings and disable otherwise.
func ConnURL(t testing.TB, dbname, user string) string {
	t.Helper()
	ensureServer(t)
	cfg, err := pgx.ParseConfig("")
	if err != nil {
		t.Fatalf("read libpq environment: %v", err)
	}
	if cfg.Host == "" || cfg.User == "" {
		t.Fatal("PGHOST and PGUSER name no server")
	}
	u := url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(cfg.User, cfg.Password),
		Host:   net.JoinHostPort(cfg.Host, strconv.Itoa(int(cfg.Port))),
		Path:   "/" + dbname,
	}
	if user != "" {
		u.User = url.UserPassword(user, RolePassword)
	}
	mode := "disable"
	if cfg.TLSConfig != nil {
		mode = "prefer"
	}
	if m := os.Getenv("PGSSLMODE"); m != "" {
		mode = m
	}
	u.RawQuery = url.Values{"sslmode": {mode}}.Encode()
	return u.String()
}

// ConnAs connects as the administrator to database dbname and closes the connection in t.Cleanup.
func ConnAs(t testing.TB, dbname string) *pgx.Conn {
	t.Helper()
	c, err := pgx.Connect(context.Background(), ConnURL(t, dbname, ""))
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = c.Close(context.Background()) })
	return c
}
