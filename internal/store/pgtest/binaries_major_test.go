package pgtest

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fakeBinaries(t *testing.T, versionLine string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\necho '" + versionLine + "'\n"
	if err := os.WriteFile(filepath.Join(dir, "bin", "postgres"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// covers: A1
func TestEmbeddedPgPinnedToMajor15(t *testing.T) {
	t.Parallel()
	if PinnedMajor != 15 {
		t.Fatalf("PinnedMajor = %d, want 15", PinnedMajor)
	}
	got, err := ParseMajor("postgres (PostgreSQL) " + string(pgVersion))
	if err != nil || got != 15 {
		t.Fatalf("embedded version %q: major %d, err %v; want 15", pgVersion, got, err)
	}
}

// covers: A2
// Not parallel: writing an executable while parallel tests fork leaks the write fd into a child
// and exec fails with ETXTBSY. Sequential tests run before parallel ones resume.
func TestPrebuiltBinariesMajorMismatchRejected(t *testing.T) {
	err := CheckBinariesMajor("postgres (PostgreSQL) 16.4", 15)
	if err == nil {
		t.Fatal("major 16 accepted, want error")
	}
	for _, want := range []string{"15", "16", "OPTDESK_PG_BINARIES"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q lacks %q", err, want)
		}
	}
	dir := fakeBinaries(t, "postgres (PostgreSQL) 16.4")
	if err := checkBinariesVersion(context.Background(), dir); err == nil || !strings.Contains(err.Error(), "16") {
		t.Fatalf("dir with 16.x binaries: got %v", err)
	}
}

// covers: A3
// Not parallel: writing an executable while parallel tests fork leaks the write fd into a child
// and exec fails with ETXTBSY. Sequential tests run before parallel ones resume.
func TestPrebuiltBinariesMajor15Accepted(t *testing.T) {
	if err := CheckBinariesMajor("postgres (PostgreSQL) 15.13", 15); err != nil {
		t.Fatal(err)
	}
	dir := fakeBinaries(t, "postgres (PostgreSQL) 15.13 (Debian 15.13-1)")
	if err := checkBinariesVersion(context.Background(), dir); err != nil {
		t.Fatal(err)
	}
}

// covers: A4
func TestPrebuiltBinariesVersionUnparsable(t *testing.T) {
	t.Parallel()
	for _, out := range []string{"", "garbage", "postgres (PostgreSQL) x.y"} {
		err := CheckBinariesMajor(out, 15)
		if err == nil || !strings.Contains(err.Error(), "unrecognized") {
			t.Fatalf("output %q: got %v, want unrecognized-version error", out, err)
		}
	}
}
