package main

import (
	"bytes"
	"encoding/json"
	"go/parser"
	"go/token"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	modulePath = "github.com/andrewrong/optdesk/"
	pagesDir   = "internal/pages/"
	routingDir = "cmd/ot"
)

// retiringPages are the page packages that are being removed; only the page itself and its routing
// files in cmd/ot (site/wire) may import them.
var retiringPages = map[string][]string{
	"market_page":    {"market", "wire"},
	"report_page":    {"report", "wire"},
	"companies_page": {"companies_", "wire"},
	"ops_today_page": {"ops_today_", "wire"},
	"advice_page":    {"advice_", "wire"},
	"macro_rates":    {"macro", "wire", "site_macro"},
}

type listedPackage struct {
	Dir          string
	ImportPath   string
	Imports      []string
	TestImports  []string
	XTestImports []string
}

func goList(t *testing.T) []listedPackage {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "go", "list", "-buildvcs=false", "-json", "./...")
	cmd.Dir = repoRoot(t)
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("go list: %v\n%s", err, stderr.String())
	}
	var pkgs []listedPackage
	dec := json.NewDecoder(&out)
	for dec.More() {
		var p listedPackage
		if err := dec.Decode(&p); err != nil {
			t.Fatalf("decode go list: %v", err)
		}
		pkgs = append(pkgs, p)
	}
	return pkgs
}

func routingFileAllowed(file, page string) bool {
	return slices.ContainsFunc(retiringPages[page], func(prefix string) bool { return strings.HasPrefix(file, prefix) })
}

func TestRetiringPagesAreOnlyImportedByThemselvesAndRouting(t *testing.T) {
	root := repoRoot(t)
	for _, p := range goList(t) {
		rel := strings.TrimPrefix(p.ImportPath, modulePath)
		all := slices.Concat(p.Imports, p.TestImports, p.XTestImports)
		for page := range retiringPages {
			target := modulePath + pagesDir + page
			if !slices.Contains(all, target) || rel == pagesDir+page || rel == routingDir {
				continue
			}
			t.Errorf("%s imports %s", rel, pagesDir+page)
		}
		if rel == routingDir {
			checkRoutingFiles(t, root, p.Dir)
		}
	}
}

func checkRoutingFiles(t *testing.T, root, dir string) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, f := range files {
		af, err := parser.ParseFile(fset, f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", f, err)
		}
		for _, imp := range af.Imports {
			path, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				t.Fatalf("%s: import %s: %v", f, imp.Path.Value, err)
			}
			page, ok := strings.CutPrefix(path, modulePath+pagesDir)
			if _, retiring := retiringPages[page]; !ok || !retiring {
				continue
			}
			if !routingFileAllowed(filepath.Base(f), page) {
				rel, _ := filepath.Rel(root, f)
				t.Errorf("%s imports %s but is not a routing file of that page", rel, pagesDir+page)
			}
		}
	}
}
