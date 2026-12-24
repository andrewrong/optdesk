//go:build pg

package setup

import (
	"context"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// appSchemaFilter keeps the schemas of the application: not the system ones, not public, not Timescale's.
const appSchemaFilter = `n.nspname NOT LIKE 'pg\_%' AND n.nspname NOT IN ('information_schema', 'public')
	AND n.nspname NOT LIKE '\_timescaledb\_%' AND n.nspname NOT LIKE 'timescaledb\_%'`

// covers: A1
// covers: A3
// covers: A8
// TestRoleGrantsMatchRegistryPG: in the migrated database every registry role holds exactly the privileges the
// registry gives it, on every table and view of the application schemas and on every schema (USAGE). A missing or an
// extra privilege fails the test and names the role, the table and the privilege. TRUNCATE is never expected, so a
// widened write fails it too.
func TestRoleGrantsMatchRegistryPG(t *testing.T) {
	ctx := context.Background()
	s := newScratch(t, true)
	if err := migrateLocked(ctx, t, s.openAs(t, testPassword), os.DirFS(migrationsDir), quietLog()); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	conn, err := pgx.Connect(ctx, adminDSN(t, s.db))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	names := make([]string, 0, len(accessRegistry))
	for name := range accessRegistry {
		if name != roleOwner {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, role := range names {
		checkTablePrivileges(ctx, t, conn, role)
		checkSchemaUsage(ctx, t, conn, role)
	}
}

func checkTablePrivileges(ctx context.Context, t *testing.T, conn *pgx.Conn, role string) {
	t.Helper()
	want := expectedTablePrivileges(role)
	rows, err := conn.Query(ctx, `
SELECT n.nspname || '.' || c.relname, p.priv,
       CASE WHEN p.priv IN ('DELETE', 'TRUNCATE') THEN has_table_privilege($1, c.oid, p.priv)
            ELSE has_any_column_privilege($1, c.oid, p.priv) END
FROM pg_class c
JOIN pg_namespace n ON n.oid = c.relnamespace
CROSS JOIN (VALUES ('SELECT'), ('INSERT'), ('UPDATE'), ('DELETE'), ('TRUNCATE'), ('REFERENCES')) AS p(priv)
WHERE c.relkind IN ('r', 'p', 'v', 'm', 'f') AND `+appSchemaFilter+`
ORDER BY 1, 2`, role)
	if err != nil {
		t.Fatalf("%s: read privileges: %v", role, err)
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() {
		var table, priv string
		var has bool
		if err := rows.Scan(&table, &priv, &has); err != nil {
			t.Fatal(err)
		}
		seen[table] = true
		switch wanted := want[table][priv]; {
		case has && !wanted:
			t.Errorf("role %s has %s on %s, the registry does not list it (extra privilege)", role, priv, table)
		case !has && wanted:
			t.Errorf("role %s lacks %s on %s, the registry lists it (missing privilege)", role, priv, table)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for table := range want {
		if !seen[table] {
			t.Errorf("role %s: the registry lists %s, which the migrated database does not have", role, table)
		}
	}
}

func checkSchemaUsage(ctx context.Context, t *testing.T, conn *pgx.Conn, role string) {
	t.Helper()
	want := expectedSchemaUsage(role)
	rows, err := conn.Query(ctx, `SELECT n.nspname, has_schema_privilege($1, n.oid, 'USAGE') FROM pg_namespace n WHERE `+
		appSchemaFilter+` ORDER BY 1`, role)
	if err != nil {
		t.Fatalf("%s: read schema privileges: %v", role, err)
	}
	defer rows.Close()
	for rows.Next() {
		var schema string
		var has bool
		if err := rows.Scan(&schema, &has); err != nil {
			t.Fatal(err)
		}
		switch {
		case has && !want[schema]:
			t.Errorf("role %s has USAGE on schema %s, none of its registry tables is there (extra privilege)", role, schema)
		case !has && want[schema]:
			t.Errorf("role %s lacks USAGE on schema %s, the registry lists a table there (missing privilege)", role, schema)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}

// expectedTablePrivileges is the privileges the registry gives role on each table: SELECT on every listed table, and
// the listed operations on the written ones.
func expectedTablePrivileges(role string) map[string]map[string]bool {
	a := accessRegistry[role]
	out := map[string]map[string]bool{}
	add := func(table, priv string) {
		if out[table] == nil {
			out[table] = map[string]bool{}
		}
		out[table][priv] = true
	}
	for _, tbl := range a.Reads {
		add(tbl, "SELECT")
	}
	for _, wr := range a.Writes {
		add(wr.Table, "SELECT")
		for _, op := range wr.Ops {
			add(wr.Table, op)
		}
	}
	return out
}

// expectedSchemaUsage is the schemas the registry gives role USAGE on: those of its tables.
func expectedSchemaUsage(role string) map[string]bool {
	out := map[string]bool{}
	for tbl := range expectedTablePrivileges(role) {
		out[tbl[:strings.Index(tbl, ".")]] = true
	}
	return out
}
