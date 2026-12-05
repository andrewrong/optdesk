package pgtest

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

var baseRoles = []string{"ot_owner", "ot_ro_pages", "ot_runner", "ot_w_series_fred"}

func TestRolesForMigrationsCoverReconcile(t *testing.T) {
	// covers: A1
	got := RolesForMigrations(t, "0002_series.sql", "0003_ops_ledger.sql")
	if !reflect.DeepEqual(got, baseRoles) {
		t.Fatalf("roles %v, want %v", got, baseRoles)
	}
}

func TestRolesForMigrationsCoverOps(t *testing.T) {
	// covers: A2
	got := RolesForMigrations(t, "0002_series.sql", "0003_ops_ledger.sql", "0018_candidates.sql", "0019_account.sql",
		"0022_optionledger.sql", "0024_flex_section.sql", "0026_position_mark.sql",
		"0027_candidate_settings_version.sql", "0037_account_alias_rename.sql")
	want := []string{"ot_owner", "ot_ro_pages", "ot_runner", "ot_w_account", "ot_w_candidate", "ot_w_optionledger",
		"ot_w_posmark", "ot_w_series_fred"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("roles %v, want %v", got, want)
	}
}

func TestRolesForMigrationsIgnoresCommentsAndLiterals(t *testing.T) {
	// covers: A3
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "migrations"), 0o755); err != nil {
		t.Fatal(err)
	}
	sql := `-- +goose Up
-- GRANT SELECT ON t TO ot_in_comment;
/* ALTER TABLE t OWNER TO ot_in_block; */
CREATE TABLE t (k text CHECK (k IN ('ot_import', 'GRANT x TO ot_in_literal')));
ALTER TABLE t OWNER TO ot_owner;
GRANT SELECT ON t TO ot_b, ot_a;
REVOKE SELECT ON t FROM ot_a;
GRANT SELECT ON t TO PUBLIC;
-- +goose Down
GRANT SELECT ON t TO ot_down;
`
	if err := os.WriteFile(filepath.Join(root, "migrations", "0001_x.sql"), []byte(sql), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	got := RolesForMigrations(t, "0001_x.sql")
	want := []string{"ot_a", "ot_b", "ot_owner"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("roles %v, want %v", got, want)
	}
}
