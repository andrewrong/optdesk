package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// runMainEnv makes the test binary act as the contracts command: TestMain calls
// main() when it is set, so the tests cross the program's real entry point.
const runMainEnv = "CONTRACTS_TEST_RUN_MAIN"

func TestMain(m *testing.M) {
	if os.Getenv(runMainEnv) == "1" {
		os.Args = append([]string{"contracts"}, strings.Fields(os.Getenv("CONTRACTS_TEST_ARGS"))...)
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

type cmdResult struct {
	stdout, stderr string
	code           int
}

// runCommand runs the contracts command in dir with args and the given extra
// environment; inherited FOREMAN_PR_BASE, PR_BODY and GITHUB_STEP_SUMMARY are dropped.
func runCommand(t *testing.T, dir string, env []string, args ...string) cmdResult {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), exe)
	cmd.Dir = dir
	for _, kv := range os.Environ() {
		switch k, _, _ := strings.Cut(kv, "="); k {
		case "FOREMAN_PR_BASE", "PR_BODY", "GITHUB_STEP_SUMMARY", runMainEnv, "CONTRACTS_TEST_ARGS":
			continue
		}
		cmd.Env = append(cmd.Env, kv)
	}
	cmd.Env = append(cmd.Env, runMainEnv+"=1", "CONTRACTS_TEST_ARGS="+strings.Join(args, " "))
	cmd.Env = append(cmd.Env, env...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err = cmd.Run()
	code := 0
	var ee *exec.ExitError
	switch {
	case errors.As(err, &ee):
		code = ee.ExitCode()
	case err != nil:
		t.Fatalf("run contracts: %v", err)
	}
	return cmdResult{stdout: out.String(), stderr: errb.String(), code: code}
}

// contractRepo builds a git repository whose commit tagged "base" holds
// contracts/datasets/a.b.r1.json and contracts/schemas/page.x.v1.json, and returns
// its directory and a writer for files in it.
func contractRepo(t *testing.T) (string, func(rel, s string)) {
	t.Helper()
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	write := func(rel, s string) {
		t.Helper()
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("contracts/datasets/a.b.r1.json", "{}\n")
	write("contracts/schemas/page.x.v1.json", "{\n\"a\": 1\n}\n")
	write("README.md", "x\n")
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-qm", "base")
	gitIn(t, dir, "tag", "base")
	return dir, write
}

// commitContractChanges adds a.b r2 (following r1) and amends page.x v1.
func commitContractChanges(t *testing.T, dir string, write func(rel, s string)) {
	t.Helper()
	write("contracts/datasets/a.b.r2.json", "{}\n")
	write("contracts/schemas/page.x.v1.json", "{\n\"b\": 2\n}\n")
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-qm", "contracts")
}

// assertOneContractsLine checks stdout is exactly one "Contracts: ..." line that
// ParseBody accepts and that agrees with want under Compare.
func assertOneContractsLine(t *testing.T, stdout string, want []Entry) {
	t.Helper()
	lines := strings.Split(strings.TrimRight(stdout, "\n"), "\n")
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "Contracts: ") {
		t.Fatalf("stdout is not exactly one Contracts line: %q", stdout)
	}
	decl, found, err := ParseBody(lines[0])
	if err != nil || !found {
		t.Fatalf("ParseBody(%q): found=%v err=%v", lines[0], found, err)
	}
	if diff := Compare(decl, want); len(diff) != 0 {
		t.Fatalf("line %q disagrees with %v: %v", lines[0], want, diff)
	}
}

func TestDeriveModePrintsContractsLine(t *testing.T) {
	t.Parallel()
	dir, write := contractRepo(t)
	commitContractChanges(t, dir, write)
	summary := filepath.Join(t.TempDir(), "summary.md")
	res := runCommand(t, dir, []string{
		"PR_BODY=Contracts: unchanged",
		"GITHUB_STEP_SUMMARY=" + summary,
	}, "-derive", "-base", "base")
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q, stdout %q", res.code, res.stderr, res.stdout)
	}
	assertOneContractsLine(t, res.stdout, []Entry{
		{ID: "a.b", Version: "r2", Kind: kindNew, Prev: "r1"},
		{ID: "page.x", Version: "v1", Kind: kindChanged},
	})
	if want := "Contracts: a.b r1->r2, page.x v1 amended before first consumer"; strings.TrimRight(res.stdout, "\n") != want {
		t.Fatalf("stdout %q, want %q", res.stdout, want)
	}
	if _, err := os.Stat(summary); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("derive mode wrote the summary file (stat err %v)", err)
	}
}

func TestDeriveModeUnchanged(t *testing.T) {
	t.Parallel()
	dir, write := contractRepo(t)
	write("README.md", "y\n")
	write("contracts/schemas/carryover.sha256", "abc\n")
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-qm", "no contract revision")
	res := runCommand(t, dir, nil, "-derive", "-base", "base")
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q", res.code, res.stderr)
	}
	if res.stdout != "Contracts: unchanged\n" && res.stdout != "Contracts: unchanged" {
		t.Fatalf("stdout %q, want exactly the line Contracts: unchanged", res.stdout)
	}
}

func TestRenderRoundTripsThroughCompare(t *testing.T) {
	t.Parallel()
	tree := []string{
		"contracts/datasets/obs.price_bar.r1.json", "contracts/datasets/obs.price_bar.r2.json",
		"contracts/schemas/page.x.v1.json", "contracts/schemas/page.y.v1.json", "contracts/schemas/page.y.v2.json",
		"contracts/proto/ibkr/v1/resolve.proto", "contracts/proto/ibkr/v2/quote.proto",
	}
	tests := []struct {
		name    string
		changes []change
	}{
		{"none", nil},
		{"new dataset record", []change{{Path: "contracts/datasets/a.b.r1.json", Status: 'A'}}},
		{"new dataset with previous version", []change{{Path: "contracts/datasets/obs.price_bar.r2.json", Status: 'A'}}},
		{"new schema", []change{{Path: "contracts/schemas/page.z.v1.json", Status: 'A'}}},
		{"new schema with previous version", []change{{Path: "contracts/schemas/page.y.v2.json", Status: 'A'}}},
		{"changed schema", []change{{Path: "contracts/schemas/page.x.v1.json", Status: 'M', Deleted: 2}}},
		{"changed dataset", []change{{Path: "contracts/datasets/obs.price_bar.r1.json", Status: 'M'}}},
		{"retired schema", []change{{Path: "contracts/schemas/page.old.v1.json", Status: 'D'}}},
		{"retired dataset", []change{{Path: "contracts/datasets/obs.old.r1.json", Status: 'D'}}},
		{"new proto", []change{{Path: "contracts/proto/ibkr/v2/quote.proto", Status: 'A'}}},
		{"additive proto", []change{{Path: "contracts/proto/ibkr/v1/resolve.proto", Status: 'M'}}},
		{"changed proto", []change{{Path: "contracts/proto/ibkr/v1/resolve.proto", Status: 'M', Deleted: 1}}},
		{"retired proto", []change{{Path: "contracts/proto/ibkr/v1/old.proto", Status: 'D'}}},
		{"every kind at once", []change{
			{Path: "contracts/datasets/a.b.r1.json", Status: 'A'},
			{Path: "contracts/datasets/obs.price_bar.r2.json", Status: 'A'},
			{Path: "contracts/schemas/page.x.v1.json", Status: 'M', Deleted: 2},
			{Path: "contracts/schemas/page.old.v1.json", Status: 'D'},
			{Path: "contracts/proto/ibkr/v2/quote.proto", Status: 'A'},
			{Path: "contracts/proto/ibkr/v1/resolve.proto", Status: 'M'},
			{Path: "contracts/proto/ibkr/v1/old.proto", Status: 'D'},
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			entries := Derive(tc.changes, tree)
			line := Render(entries)
			if strings.Contains(strings.TrimRight(line, "\n"), "\n") {
				t.Fatalf("Render returned more than one line: %q", line)
			}
			if len(entries) == 0 && strings.TrimRight(line, "\n") != "Contracts: unchanged" {
				t.Fatalf("Render(nil) = %q, want Contracts: unchanged", line)
			}
			decl, found, err := ParseBody("body text\n" + line + "\n")
			if err != nil || !found {
				t.Fatalf("ParseBody(%q): found=%v err=%v", line, found, err)
			}
			if len(decl) != len(entries) {
				t.Fatalf("line %q parsed to %d entries, want %d", line, len(decl), len(entries))
			}
			if diff := Compare(decl, entries); len(diff) != 0 {
				t.Fatalf("line %q disagrees with %v: %v", line, entries, diff)
			}
		})
	}
}

func TestDeriveModeBaseFromEnv(t *testing.T) {
	t.Parallel()
	dir, write := contractRepo(t)
	gitIn(t, dir, "update-ref", "refs/remotes/origin/release", "base")
	commitContractChanges(t, dir, write)

	t.Run("uses origin/FOREMAN_PR_BASE", func(t *testing.T) {
		t.Parallel()
		res := runCommand(t, dir, []string{"FOREMAN_PR_BASE=release"}, "-derive")
		if res.code != 0 {
			t.Fatalf("exit %d, stderr %q", res.code, res.stderr)
		}
		assertOneContractsLine(t, res.stdout, []Entry{
			{ID: "a.b", Version: "r2", Kind: kindNew, Prev: "r1"},
			{ID: "page.x", Version: "v1", Kind: kindChanged},
		})
	})
	t.Run("explicit base wins over env", func(t *testing.T) {
		t.Parallel()
		head := strings.TrimSpace(gitOut(t, dir, "rev-parse", "HEAD"))
		res := runCommand(t, dir, []string{"FOREMAN_PR_BASE=release"}, "-derive", "-base", head)
		if res.code != 0 {
			t.Fatalf("exit %d, stderr %q", res.code, res.stderr)
		}
		if strings.TrimRight(res.stdout, "\n") != "Contracts: unchanged" {
			t.Fatalf("stdout %q, want Contracts: unchanged for base HEAD", res.stdout)
		}
	})
	t.Run("git error exits nonzero", func(t *testing.T) {
		t.Parallel()
		res := runCommand(t, dir, []string{"FOREMAN_PR_BASE=no-such-branch"}, "-derive")
		if res.code == 0 {
			t.Fatalf("exit 0 for a missing base, stdout %q", res.stdout)
		}
		if strings.Contains(res.stdout, "Contracts:") {
			t.Fatalf("stdout carries a Contracts line on error: %q", res.stdout)
		}
		if res.stderr == "" {
			t.Fatal("no error on stderr")
		}
	})
	t.Run("neither base nor env exits 2", func(t *testing.T) {
		t.Parallel()
		res := runCommand(t, dir, nil, "-derive")
		if res.code != 2 {
			t.Fatalf("exit %d, want 2; stdout %q stderr %q", res.code, res.stdout, res.stderr)
		}
		if strings.Contains(res.stdout, "Contracts:") {
			t.Fatalf("stdout carries a Contracts line on error: %q", res.stdout)
		}
	})
}

func TestWithoutDeriveKeepsSummaryAndBodyCheck(t *testing.T) {
	t.Parallel()
	dir, write := contractRepo(t)
	gitIn(t, dir, "update-ref", "refs/remotes/origin/release", "base")
	commitContractChanges(t, dir, write)

	t.Run("base still required even with FOREMAN_PR_BASE", func(t *testing.T) {
		t.Parallel()
		res := runCommand(t, dir, []string{"FOREMAN_PR_BASE=release"})
		if res.code != 2 {
			t.Fatalf("exit %d, want 2; stderr %q", res.code, res.stderr)
		}
	})
	t.Run("markdown summary and body check", func(t *testing.T) {
		t.Parallel()
		summary := filepath.Join(t.TempDir(), "summary.md")
		res := runCommand(t, dir, []string{"PR_BODY=Contracts: unchanged", "GITHUB_STEP_SUMMARY=" + summary}, "-base", "base")
		if res.code != 1 {
			t.Fatalf("exit %d, want 1 for a disagreeing body; stderr %q", res.code, res.stderr)
		}
		if !strings.Contains(res.stdout, "### Contracts derived from the diff") {
			t.Fatalf("stdout lacks the markdown summary: %q", res.stdout)
		}
		if !strings.Contains(res.stderr, "derived but not declared: a.b r1->r2") {
			t.Fatalf("stderr lacks the disagreement: %q", res.stderr)
		}
		b, err := os.ReadFile(summary)
		if err != nil || !strings.Contains(string(b), "`a.b`") {
			t.Fatalf("summary file %q err %v", b, err)
		}
	})
}

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return string(out)
}
