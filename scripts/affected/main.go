// Command affected prints the go test arguments for a list of changed files.
//
// Usage: go run ./scripts/affected -mod <module> -deps <file> < changed.txt
//
// stdin holds one changed path per line, relative to the repository root. The
// -deps file is the output of go list -f '{{.ImportPath}} {{join .Deps " "}}
// {{join .TestImports " "}} {{join .XTestImports " "}}' ./... .
package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"strings"
)

// everything is the go test argument for all packages.
const everything = "./..."

// wideFiles and wideDirs change every package when they change. Beside the
// build configuration they name what tests of several packages read, where the
// import graph does not connect the readers to the file.
var (
	wideFiles = []string{
		"go.mod", "go.sum", ".golangci.yml", "mise.toml", "docs/design/modules.md",
		"docs/conventions/register.toml",    // compute/rules, compute/alertrules
		"internal/compute/rules/rules.json", // compute/own, compute/alertrules
	}
	wideDirs = []string{"contracts/", ".github/", "migrations/", "web/fixtures/", "web/src/generated/"}
)

// readByTest names the files outside any package that the tests of one package
// read, by path or by directory, with that package's directory.
var readByTest = map[string]string{
	"docs/contracts/ot/jobs/":                 "cmd/ot",
	"docs/deploy/compute-figures-backfill.md": "internal/jobs/computefigures",
	"pyside/tests/refbars/":                   "internal/sources/yfinance",
	"tools/compute-golden/":                   "internal/compute/contracttest",
}

// noGoFiles and noGoDirs name what no Go test reads, apart from the entries of
// readByTest and the wide lists.
var (
	noGoFiles = []string{
		"README.md", "AGENTS.md", "LICENSE", ".gitignore", ".rgignore",
		"package.json", "pnpm-lock.yaml", "pnpm-workspace.yaml",
		"frontend-whitelist.json", "scripts/check-frontend-deps.mjs",
	}
	noGoDirs = []string{"web/", "pyside/", "docs/", "tools/ot-flex-export/"}
)

// graph is the module as go list reports it: every package by its directory,
// with the import paths it depends on, itself included.
type graph map[string][]string

func parseGraph(mod, deps string) graph {
	g := graph{}
	for line := range strings.SplitSeq(deps, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		dir := strings.TrimPrefix(strings.TrimPrefix(fields[0], mod), "/")
		if dir == "" {
			dir = "."
		}
		g[dir] = fields
	}
	return g
}

// dependents are the packages that are, or import, one of the packages in dirs.
func (g graph) dependents(mod string, dirs map[string]bool) []string {
	want := map[string]bool{}
	for d := range dirs {
		want[path.Join(mod, d)] = true
	}
	var out []string
	for dir, imports := range g {
		if slices.ContainsFunc(imports, func(p string) bool { return want[p] }) {
			out = append(out, pattern(dir))
		}
	}
	slices.Sort(out)
	return out
}

func pattern(dir string) string {
	if dir == "." {
		return "."
	}
	return "./" + dir
}

func hasPrefixIn(file string, dirs []string) bool {
	return slices.ContainsFunc(dirs, func(d string) bool { return strings.HasPrefix(file, d) })
}

func readerOf(file string) (string, bool) {
	for name, dir := range readByTest {
		if file == name || strings.HasSuffix(name, "/") && strings.HasPrefix(file, name) {
			return dir, true
		}
	}
	return "", false
}

func wide(file string) bool {
	// compute/ruleparam reads these configurations without importing the job.
	if ok, err := path.Match("internal/jobs/optioncandidates/*.toml", file); ok && err == nil {
		return true
	}
	return slices.Contains(wideFiles, file) || hasPrefixIn(file, wideDirs)
}

// owner is the nearest package directory at or above dir.
func (g graph) owner(dir string) (string, bool) {
	for ; dir != "."; dir = path.Dir(dir) {
		if _, ok := g[dir]; ok {
			return dir, true
		}
	}
	return "", false
}

// testdataParent gives the directory holding the outermost testdata directory
// on the path of file.
func testdataParent(file string) (string, bool) {
	before, _, found := strings.Cut("/"+file, "/testdata/")
	return path.Clean("./" + strings.TrimPrefix(before, "/")), found
}

// selectPackages gives the go test arguments for the changed files. A file it
// knows nothing about selects everything.
func selectPackages(mod string, changed []string, g graph) []string {
	dirs := map[string]bool{}  // changed packages: they and their importers run
	alone := map[string]bool{} // packages that run for a file their test reads
	for _, file := range changed {
		if wide(file) {
			return []string{everything}
		}
		if dir, ok := readerOf(file); ok {
			alone[pattern(dir)] = true
			continue
		}
		start := path.Dir(file)
		parent, inTestdata := testdataParent(file)
		if inTestdata {
			start = parent
		} else if strings.HasSuffix(file, ".go") {
			dirs[start] = true
			continue
		}
		if dir, ok := g.owner(start); ok {
			dirs[dir] = true
		} else if !slices.Contains(noGoFiles, file) && !hasPrefixIn(file, noGoDirs) {
			return []string{everything}
		}
	}
	out := g.dependents(mod, dirs)
	for p := range alone {
		out = append(out, p)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func run(args []string, stdin io.Reader, stdout io.Writer) error {
	fl := flag.NewFlagSet("affected", flag.ContinueOnError)
	mod := fl.String("mod", "", "module path (go list -m)")
	depsFile := fl.String("deps", "", "file holding the go list output")
	if err := fl.Parse(args); err != nil {
		return fmt.Errorf("parse flags: %w", err)
	}
	if *mod == "" || *depsFile == "" {
		return fmt.Errorf("-mod and -deps are required")
	}
	deps, err := os.ReadFile(*depsFile)
	if err != nil {
		return fmt.Errorf("read deps: %w", err)
	}
	var changed []string
	lines := bufio.NewScanner(stdin)
	for lines.Scan() {
		if file := lines.Text(); file != "" {
			changed = append(changed, file)
		}
	}
	if err := lines.Err(); err != nil {
		return fmt.Errorf("read changed files: %w", err)
	}
	g := parseGraph(*mod, string(deps))
	if len(g) == 0 {
		return fmt.Errorf("%s lists no package", *depsFile)
	}
	fmt.Fprintln(stdout, strings.Join(selectPackages(*mod, changed, g), " "))
	return nil
}

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "affected:", err)
		os.Exit(1)
	}
}
