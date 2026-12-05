package pgtest

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
)

// PinnedMajor is the PostgreSQL major version the embedded test server and OPTDESK_PG_BINARIES must have: production
// runs 15.x and CI uses timescaledb pg15.
const PinnedMajor = 15

var versionRe = regexp.MustCompile(`PostgreSQL\)\s+(\d+)(?:\.\d+)*`)

// ParseMajor extracts the major version from `postgres --version` output such as "postgres (PostgreSQL) 15.13".
func ParseMajor(versionOutput string) (int, error) {
	m := versionRe.FindStringSubmatch(versionOutput)
	if m == nil {
		return 0, fmt.Errorf("unrecognized postgres version output %q", versionOutput)
	}
	return strconv.Atoi(m[1])
}

// CheckBinariesMajor returns an error naming OPTDESK_PG_BINARIES, the expected and the found major when versionOutput
// is not major wantMajor, or when no major can be read from it.
func CheckBinariesMajor(versionOutput string, wantMajor int) error {
	got, err := ParseMajor(versionOutput)
	if err != nil {
		return fmt.Errorf("OPTDESK_PG_BINARIES: %w", err)
	}
	if got != wantMajor {
		return fmt.Errorf("OPTDESK_PG_BINARIES holds PostgreSQL major %d, want major %d (15.x binaries)", got, wantMajor)
	}
	return nil
}

// checkBinariesVersion runs <dir>/bin/postgres --version (no server is started) and checks its major against PinnedMajor.
func checkBinariesVersion(ctx context.Context, dir string) error {
	out, err := exec.CommandContext(ctx, filepath.Join(dir, "bin", "postgres"), "--version").Output()
	if err != nil {
		return fmt.Errorf("OPTDESK_PG_BINARIES=%s: run postgres --version: %w", dir, err)
	}
	return CheckBinariesMajor(string(out), PinnedMajor)
}
