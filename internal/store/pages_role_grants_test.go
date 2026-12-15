package store_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	grantStmt = regexp.MustCompile(`(?is)\bGRANT\b[^;]*;`)
	opsRef    = regexp.MustCompile(`(?i)(\bSCHEMA\s+ops\b|\bops\.)`)
)

// TestPagesRoleHasNoOpsGrant: pages read the rd views and never a base table, so no migration may grant ot_ro_pages
// anything on the ops schema or its tables (the Up part; a Down part only revokes).
func TestPagesRoleHasNoOpsGrant(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob(filepath.Join("..", "..", "migrations", "*.sql"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no migrations found: %v", err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		up, _, _ := strings.Cut(string(b), "-- +goose Down")
		for _, g := range grantStmt.FindAllString(up, -1) {
			if strings.Contains(g, "ot_ro_pages") && opsRef.MatchString(g) {
				t.Errorf("%s grants ot_ro_pages on ops: %s", filepath.Base(f), g)
			}
		}
	}
}
