package pgtest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

var nonIdent = regexp.MustCompile(`[^a-z0-9]+`)

// NewDatabase makes a throwaway database on the server the libpq environment names, named from the test and a random
// suffix, creates the roles when missing (login, password RolePassword), applies the Up section of each migration file
// of migrations/ in order, grants the roles CONNECT and drops the database in t.Cleanup. It returns the name; connect
// with ConnURL.
func NewDatabase(t testing.TB, roles []string, files ...string) string {
	t.Helper()
	ctx := context.Background()
	ensureServer(t)
	cfg, err := pgx.ParseConfig("")
	if err != nil || cfg.Database == "" {
		t.Fatalf("PGDATABASE names no database: %v", err)
	}
	admin, err := pgx.Connect(ctx, ConnURL(t, cfg.Database, ""))
	if err != nil {
		t.Fatalf("connect admin: %v", err)
	}
	ensureRoles(ctx, t, admin, mergeRoles(roles, RolesForMigrations(t, files...)))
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
	c, err := pgx.Connect(ctx, ConnURL(t, name, ""))
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = c.Close(ctx) }()
	for _, f := range files {
		applyUp(ctx, t, c, f)
	}
	for _, r := range roles {
		if _, err := admin.Exec(ctx, `GRANT CONNECT ON DATABASE "`+name+`" TO `+r); err != nil {
			t.Fatal(err)
		}
	}
	return name
}

// mergeRoles returns the union of the two lists, in first-seen order.
func mergeRoles(a, b []string) []string {
	out := append([]string(nil), a...)
	for _, r := range b {
		if !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	return out
}

// ensureRoles creates the roles when missing, under an advisory lock: roles are shared by every database of the server
// and the tests run in parallel.
func ensureRoles(ctx context.Context, t testing.TB, admin *pgx.Conn, roles []string) {
	t.Helper()
	if _, err := admin.Exec(ctx, `SELECT pg_advisory_lock(54)`); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = admin.Exec(ctx, `SELECT pg_advisory_unlock(54)`) }()
	for _, r := range roles {
		var have bool
		if err := admin.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = $1)`, r).Scan(&have); err != nil {
			t.Fatal(err)
		}
		if have {
			continue
		}
		if _, err := admin.Exec(ctx, "CREATE ROLE "+r+" LOGIN PASSWORD '"+RolePassword+"'"); err != nil {
			t.Fatalf("create role %s: %v", r, err)
		}
	}
}

func applyUp(ctx context.Context, t testing.TB, c *pgx.Conn, file string) {
	t.Helper()
	dir, err := MigrationsDir()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, file))
	if err != nil {
		t.Fatal(err)
	}
	up, _, _ := strings.Cut(string(raw), "-- +goose Down")
	if strings.Contains(up, "timescaledb") {
		RequireTimescale(t)
	}
	if _, err := c.Exec(ctx, strings.Replace(up, "-- +goose Up", "", 1)); err != nil {
		t.Fatalf("apply %s: %v", file, err)
	}
}

// MigrationsDir finds migrations/ by walking up from the working directory to the directory holding go.mod; it does
// not depend on source paths, so it works under -trimpath.
func MigrationsDir() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("working directory: %w", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return filepath.Join(dir, "migrations"), nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("go.mod not found above the working directory")
		}
		dir = parent
	}
}

var (
	sqlNoise     = regexp.MustCompile(`(?s)--[^\n]*|/\*.*?\*/|'(?:[^']|'')*'`)
	ownerClause  = regexp.MustCompile(`(?i)\bOWNER\s+TO\s+([a-z_][a-z0-9_$]*)`)
	grantClause  = regexp.MustCompile(`(?is)^\s*GRANT\b.*?\sTO\s+(.*)$`)
	revokeClause = regexp.MustCompile(`(?is)^\s*REVOKE\b.*?\sFROM\s+(.*)$`)
	roleName     = regexp.MustCompile(`(?i)^[a-z_][a-z0-9_$]*$`)
)

// RolesForMigrations returns the sorted, de-duplicated roles the Up section of each migration file names in OWNER TO,
// GRANT ... TO and REVOKE ... FROM clauses; comments and string literals are ignored. It needs no Postgres.
func RolesForMigrations(t testing.TB, files ...string) []string {
	t.Helper()
	dir, err := MigrationsDir()
	if err != nil {
		t.Fatal(err)
	}
	set := map[string]bool{}
	for _, f := range files {
		raw, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil {
			t.Fatal(err)
		}
		up, _, _ := strings.Cut(string(raw), "-- +goose Down")
		for _, r := range rolesInSQL(up) {
			set[r] = true
		}
	}
	roles := make([]string, 0, len(set))
	for r := range set {
		roles = append(roles, r)
	}
	sort.Strings(roles)
	return roles
}

func rolesInSQL(sql string) []string {
	var out []string
	for stmt := range strings.SplitSeq(sqlNoise.ReplaceAllString(sql, " "), ";") {
		for _, m := range ownerClause.FindAllStringSubmatch(stmt, -1) {
			out = append(out, m[1])
		}
		for _, re := range []*regexp.Regexp{grantClause, revokeClause} {
			if m := re.FindStringSubmatch(stmt); m != nil {
				out = append(out, roleList(m[1])...)
			}
		}
	}
	return out
}

// roleList reads the comma-separated role names at the head of a TO / FROM list, dropping the pseudo-roles.
func roleList(list string) []string {
	var out []string
	for w := range strings.SplitSeq(list, ",") {
		f := strings.Fields(w)
		if len(f) == 0 || !roleName.MatchString(f[0]) {
			continue
		}
		switch strings.ToUpper(f[0]) {
		case "PUBLIC", "CURRENT_USER", "CURRENT_ROLE", "SESSION_USER", "GROUP":
			continue
		}
		out = append(out, f[0])
	}
	return out
}
