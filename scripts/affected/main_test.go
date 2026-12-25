package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// deps is the go list output of a small module: cmd/ot imports the job and
// page packages, pages/b imports pages/a, and x is imported by nobody.
const deps = `m/cmd/ot m/internal/jobs/fx m/internal/pages/a m/internal/pages/b m/internal/clock
m/internal/jobs/fx m/internal/clock
m/internal/clock
m/internal/pages/a
m/internal/pages/b m/internal/pages/a
m/internal/x
m/internal/compute/rules
m/internal/compute/alertrules
m/internal/compute/contracttest
m/internal/compute/ruleparam
m/internal/jobs/optioncandidates
m/internal/jobs/computefigures
m/internal/sources/yfinance
`

// selected runs the program on changed and gives what it prints.
func selected(t *testing.T, changed ...string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "deps.txt")
	if err := os.WriteFile(file, []byte(deps), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	in := strings.NewReader(strings.Join(changed, "\n") + "\n")
	if err := run([]string{"-mod", "m", "-deps", file}, in, &out); err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(out.String())
}

type selection struct {
	changed, want string
}

func check(t *testing.T, cases []selection) {
	t.Helper()
	for _, c := range cases {
		if got := selected(t, strings.Fields(c.changed)...); got != c.want {
			t.Errorf("changed %q: got %q, want %q", c.changed, got, c.want)
		}
	}
}

func TestAffectedGoFilesUnchanged(t *testing.T) {
	t.Parallel()
	// covers: A4
	check(t, []selection{
		{"internal/pages/a/page.go", "./cmd/ot ./internal/pages/a ./internal/pages/b"},
		{"internal/clock/clock_test.go internal/x/x.go", "./cmd/ot ./internal/clock ./internal/jobs/fx ./internal/x"},
		{"internal/gone/gone.go", ""},
		{"go.mod", "./..."},
		{"go.sum", "./..."},
		{".golangci.yml", "./..."},
		{"docs/design/modules.md", "./..."},
		{"contracts/schemas/page.json", "./..."},
		{".github/workflows/ci-go.yml internal/x/x.go", "./..."},
	})
}

func TestAffectedTestdata(t *testing.T) {
	t.Parallel()
	// covers: A2
	check(t, []selection{
		{"internal/pages/a/testdata/ok.json", "./cmd/ot ./internal/pages/a ./internal/pages/b"},
		{"internal/x/testdata/sub/testdata/deep.xml", "./internal/x"},
		{"internal/x/testdata/fake/fake.go", "./internal/x"},
		{"cmd/ot/testdata/in.txt", "./cmd/ot"},
	})
}

func TestAffectedJobToml(t *testing.T) {
	t.Parallel()
	// covers: A1
	check(t, []selection{
		{"internal/jobs/fx/job.toml", "./cmd/ot ./internal/jobs/fx"},
		{"internal/jobs/fx/intraday.toml", "./cmd/ot ./internal/jobs/fx"},
		{"internal/pages/a/assets/deep/list.json", "./cmd/ot ./internal/pages/a ./internal/pages/b"},
	})
}

func TestAffectedSharedFilesRunAll(t *testing.T) {
	t.Parallel()
	// covers: A3
	check(t, []selection{
		{"migrations/0001_a.sql", "./..."},
		{"web/fixtures/macro-page/ok.json", "./..."},
		{"web/src/generated/page.ts", "./..."},
		{"mise.toml", "./..."},
		{"docs/conventions/register.toml", "./..."},
		{"internal/compute/rules/rules.json", "./..."},
		{"internal/jobs/optioncandidates/job_jp.toml", "./..."},
		// A file nothing is known about.
		{"buf.yaml", "./..."},
		{"internal/orphan.json", "./..."},
		{"newdir/data.csv", "./..."},
		{"internal/x/x.go migrations/0001_a.sql", "./..."},
	})
}

func TestAffectedWebOnlySelectsNone(t *testing.T) {
	t.Parallel()
	// covers: A5
	check(t, []selection{
		{"web/src/pages/a/View.vue web/src/main.ts web/test/pages/a.test.ts", ""},
		{"web/src/pages/a/testdata/ok.json package.json pnpm-lock.yaml pnpm-workspace.yaml", ""},
		{"frontend-whitelist.json scripts/check-frontend-deps.mjs", ""},
		{"pyside/src/optdesk/calendar/api.py tools/ot-flex-export/pyproject.toml", ""},
		{"README.md AGENTS.md LICENSE .gitignore .rgignore docs/design/plan.md", ""},
		{"web/src/main.ts internal/x/x.go", "./internal/x"},
	})
}

// A file outside the packages that one package's test reads selects that package.
func TestAffectedFilesReadByOneTest(t *testing.T) {
	t.Parallel()
	// covers: A5
	check(t, []selection{
		{"docs/contracts/ot/jobs/fx.md", "./cmd/ot"},
		{"docs/deploy/compute-figures-backfill.md", "./internal/jobs/computefigures"},
		{"pyside/tests/refbars/answer.json", "./internal/sources/yfinance"},
		{"tools/compute-golden/gen.py", "./internal/compute/contracttest"},
	})
}
