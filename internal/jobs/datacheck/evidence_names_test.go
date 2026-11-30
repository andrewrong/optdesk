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
		fset := token.NewFileSet()
		af, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		checkCount := func(cl *ast.CompositeLit) {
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
		}
		ast.Inspect(af, func(n ast.Node) bool {
			cl, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			isCount := func(e ast.Expr) bool {
				sel, ok := e.(*ast.SelectorExpr)
				return ok && sel.Sel.Name == "Count"
			}
			var lits []*ast.CompositeLit
			if at, ok := cl.Type.(*ast.ArrayType); ok && isCount(at.Elt) {
				for _, e := range cl.Elts { // elements may omit the type: {{Name: "x"}}
					if el, ok := e.(*ast.CompositeLit); ok {
						lits = append(lits, el)
					}
				}
			} else if cl.Type != nil && isCount(cl.Type) {
				lits = append(lits, cl)
			}
			for _, one := range lits {
				checkCount(one)
			}
			return true
		})
	}
	if seen < 16 {
		t.Fatalf("found only %d evidence names; the scan is broken", seen)
	}
}
