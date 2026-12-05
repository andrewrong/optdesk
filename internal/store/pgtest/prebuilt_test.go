package pgtest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// covers: A1
func TestMigrationsFoundUnderTrimpath(t *testing.T) {
	t.Parallel()
	dir, err := MigrationsDir()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "0001_master_session_day.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "-- +goose Up") {
		t.Fatalf("migration 0001 has no goose Up marker")
	}
}

// covers: A2
func TestSelectConfigPrebuiltBinaries(t *testing.T) {
	t.Parallel()
	cfg := SelectConfig(envOf(map[string]string{"OPTDESK_PG_BINARIES": "/opt/pg16"}))
	if !cfg.Embedded || cfg.BinariesPath != "/opt/pg16" {
		t.Fatalf("got %+v, want embedded with BinariesPath /opt/pg16", cfg)
	}
	if got := SelectConfig(envOf(map[string]string{})).BinariesPath; got != "" {
		t.Fatalf("unset variable must leave BinariesPath empty, got %q", got)
	}
}

// covers: A2
func TestPrebuiltBinariesMissingPgCtl(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	err := CheckBinaries(dir)
	if err == nil || !strings.Contains(err.Error(), "OPTDESK_PG_BINARIES") || !strings.Contains(err.Error(), dir) {
		t.Fatalf("want error naming variable and path %s, got %v", dir, err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bin", "pg_ctl"), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := CheckBinaries(dir); err != nil {
		t.Fatalf("pg_ctl present: %v", err)
	}
}
