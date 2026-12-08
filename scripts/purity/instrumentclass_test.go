package purity

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// instrumentAllowlist lists the package directories (and everything below them) that still guess the class of an
// instrument themselves. It is temporary: R-optdesk-173 and R-optdesk-174 migrate them and shrink it to empty.
var instrumentAllowlist = []string{
	"internal/jobs", "cmd/ot", "internal/compute", "internal/pages", "internal/runner",
}

// classLiterals are the string literals only internal/instrumentclass may use to decide a class.
var classLiterals = map[string]string{
	`"STK"`: "IBKR secType", `"CASH"`: "IBKR secType", `"IND"`: "IBKR secType", `"OPT"`: "IBKR secType",
	`"XNYS"`: "calendar MIC", `"XTKS"`: "calendar MIC",
	`"TSEJ"`: "Tokyo exchange", `".T"`: "Tokyo suffix",
}

// nameOf is the last identifier of an operand, lower-cased: x.Currency is "currency".
func nameOf(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.Ident:
		return strings.ToLower(v.Name)
	case *ast.SelectorExpr:
		return strings.ToLower(v.Sel.Name)
	case *ast.ParenExpr:
		return nameOf(v.X)
	}
	return ""
}

func isLit(e ast.Expr, lits ...string) (string, bool) {
	b, ok := e.(*ast.BasicLit)
	if !ok || b.Kind != token.STRING {
		return "", false
	}
	for _, l := range lits {
		if b.Value == l {
			return l, true
		}
	}
	return "", false
}

// classFindings reports the guesses of one file as "line: reason".
func classFindings(fset *token.FileSet, f *ast.File) []string {
	var out []string
	add := func(p token.Pos, why string) { out = append(out, fset.Position(p).String()+": "+why) }
	ast.Inspect(f, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.BasicLit:
			if why, ok := classLiterals[v.Value]; ok && v.Kind == token.STRING {
				add(v.Pos(), why+" literal "+v.Value)
			}
		case *ast.BinaryExpr:
			if v.Op != token.EQL && v.Op != token.NEQ {
				break
			}
			for _, side := range [][2]ast.Expr{{v.X, v.Y}, {v.Y, v.X}} {
				if _, ok := isLit(side[1], `"JPY"`, `"USD"`); ok && strings.Contains(nameOf(side[0]), "currency") {
					add(v.Pos(), "currency compared to a literal")
				}
			}
		case *ast.CaseClause:
			for _, e := range v.List {
				if _, ok := isLit(e, `"JPY"`, `"USD"`); ok {
					add(e.Pos(), "currency literal in a case")
				}
			}
		case *ast.CallExpr:
			if dotTest(v) {
				add(v.Pos(), "symbol tested for a dot")
			}
		}
		return true
	})
	return out
}

// dotTest is strings.Contains/Index/ContainsRune/IndexByte(<symbol>, ".").
func dotTest(c *ast.CallExpr) bool {
	sel, ok := c.Fun.(*ast.SelectorExpr)
	if !ok || len(c.Args) != 2 {
		return false
	}
	if pkg, ok := sel.X.(*ast.Ident); !ok || pkg.Name != "strings" {
		return false
	}
	switch sel.Sel.Name {
	case "Contains", "Index", "ContainsRune", "IndexByte", "ContainsAny":
	default:
		return false
	}
	arg, ok := c.Args[1].(*ast.BasicLit)
	if !ok || (arg.Value != `"."` && arg.Value != `'.'`) {
		return false
	}
	return strings.Contains(nameOf(c.Args[0]), "symbol")
}

func allowed(rel string) bool {
	for _, a := range instrumentAllowlist {
		if rel == a || strings.HasPrefix(rel, a+"/") {
			return true
		}
	}
	return false
}

// TestInstrumentClassSingleSource: outside internal/instrumentclass and the temporary allowlist, no Go package
// decides the class of an instrument from currency, exchange, MIC, secType, the .T suffix or a dot in the symbol.
func TestInstrumentClassSingleSource(t *testing.T) {
	t.Parallel()
	var found []string
	err := filepath.WalkDir(repoRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(repoRoot, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", "web", "pyside", "gen", "genpb", "testdata", "instrumentclass", "purity":
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || allowed(filepath.ToSlash(filepath.Dir(rel))) {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, rel, src, 0)
		if err != nil {
			return err
		}
		found = append(found, classFindings(fset, f)...)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(found)
	for _, s := range found {
		t.Error(s)
	}
}

func TestInstrumentClassScannerFindsGuesses(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"currency":  `package p; func f(c string) bool { return c == "JPY" }`,
		"secType":   `package p; var s = "CASH"`,
		"mic":       `package p; func f() string { return "XTKS" }`,
		"exchange":  `package p; var e = "TSEJ"`,
		"suffix":    `package p; var s = ".T"`,
		"dot":       `package p; import "strings"; func f(symbol string) bool { return strings.Contains(symbol, ".") }`,
		"caseofcur": `package p; func f(c string) { switch c { case "USD": } }`,
	}
	for name, src := range cases {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, name+".go", src, 0)
		if err != nil {
			t.Fatal(err)
		}
		// "currency" compares c, whose name has no "currency": only a Currency-named operand counts.
		if name == "currency" {
			src = strings.Replace(src, "c string", "currency string", 1)
			src = strings.Replace(src, "c ==", "currency ==", 1)
			if f, err = parser.ParseFile(fset, name+".go", src, 0); err != nil {
				t.Fatal(err)
			}
		}
		if len(classFindings(fset, f)) == 0 {
			t.Errorf("%s: guess not found", name)
		}
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "ok.go", `package p; import "strings"; func f(name string) bool { return strings.Contains(name, ".") }`, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := classFindings(fset, f); len(got) != 0 {
		t.Errorf("clean source reported: %v", got)
	}
}
