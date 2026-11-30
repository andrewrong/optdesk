package datacheck

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/store/finding"
)

func isCountType(e ast.Expr) bool {
	sel, ok := e.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "Count"
}

// countLits returns the finding.Count composite literals that cl is or holds.
func countLits(cl *ast.CompositeLit) []*ast.CompositeLit {
	var lits []*ast.CompositeLit
	if at, ok := cl.Type.(*ast.ArrayType); ok && isCountType(at.Elt) {
		for _, e := range cl.Elts { // elements may omit the type: {{Name: "x"}}
			if el, ok := e.(*ast.CompositeLit); ok {
				lits = append(lits, el)
			}
		}
	} else if cl.Type != nil && isCountType(cl.Type) {
		lits = append(lits, cl)
	}
	return lits
}

// checkCount verifies the Name field of one Count literal and returns how many names it checked.
func checkCount(t *testing.T, fset *token.FileSet, cl *ast.CompositeLit) int {
	t.Helper()
	seen := 0
	for _, el := range cl.Elts {
		kv, ok := el.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		if k, ok := kv.Key.(*ast.Ident); !ok || k.Name != "Name" {
			continue
		}
		lit, ok := kv.Value.(*ast.BasicLit)
		if !ok {
			t.Errorf("%s: evidence name is not a string literal", fset.Position(kv.Pos()))
			continue
		}
		name, _ := strconv.Unquote(lit.Value)
		seen++
		if !finding.ValidEvidenceName(name) {
			t.Errorf("%s: evidence name %q is not in finding.EvidenceNames", fset.Position(lit.Pos()), name)
		}
	}
	return seen
}

func checkFile(t *testing.T, f string) int {
	t.Helper()
	fset := token.NewFileSet()
	af, err := parser.ParseFile(fset, f, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	ast.Inspect(af, func(n ast.Node) bool {
		if cl, ok := n.(*ast.CompositeLit); ok {
			for _, one := range countLits(cl) {
				seen += checkCount(t, fset, one)
			}
		}
		return true
	})
	return seen
}

// TestRuleEvidenceNamesInVocabulary: every finding.Count{Name: "..."} the package builds is a name the
// writer accepts (finding.EvidenceNames), so a new name that is not in the vocabulary fails here.
func TestRuleEvidenceNamesInVocabulary(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		seen += checkFile(t, f)
	}
	if seen < 16 {
		t.Fatalf("found only %d evidence names; the scan is broken", seen)
	}
}
