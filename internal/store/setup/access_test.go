package setup

import (
	"slices"
	"strings"
	"testing"
)

// covers: A4
func TestAccessRegistryCoversAllRoles(t *testing.T) {
	t.Parallel()
	for _, r := range roles {
		if _, ok := accessRegistry[r.name]; !ok {
			t.Errorf("role %s of setup.go has no entry in accessRegistry", r.name)
		}
	}
	for name := range accessRegistry {
		if !slices.ContainsFunc(roles, func(r roleSpec) bool { return r.name == name }) {
			t.Errorf("accessRegistry names %s, which setup.go does not declare", name)
		}
	}
}

// TestAccessRegistryEntriesAreWellFormed: every table is schema.table, a write names only INSERT, UPDATE, DELETE or
// REFERENCES (never TRUNCATE), and a non-owner role has at least one table.
func TestAccessRegistryEntriesAreWellFormed(t *testing.T) {
	t.Parallel()
	allowed := []string{"INSERT", "UPDATE", "DELETE", "REFERENCES"}
	for name, a := range accessRegistry {
		if name != roleOwner && len(a.Writes)+len(a.Reads) == 0 {
			t.Errorf("%s: no table", name)
		}
		for _, w := range a.Writes {
			if strings.Count(w.Table, ".") != 1 {
				t.Errorf("%s: write table %q is not schema.table", name, w.Table)
			}
			if len(w.Ops) == 0 {
				t.Errorf("%s: %s has no operation", name, w.Table)
			}
			for _, op := range w.Ops {
				if !slices.Contains(allowed, op) {
					t.Errorf("%s: %s has operation %q, want one of %v", name, w.Table, op, allowed)
				}
			}
		}
		for _, tbl := range a.Reads {
			if strings.Count(tbl, ".") != 1 {
				t.Errorf("%s: read table %q is not schema.table", name, tbl)
			}
		}
	}
}
