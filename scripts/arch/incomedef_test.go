package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Design: docs/design/option-income-definition.md. The option income figures have one definition
// (optionresult.OptionIncomeDefinition); the pages and the figure code only place them.

// incomeUsers are the non-test files that must not judge a currency, an opening day or a close day themselves.
var incomeUsers = []string{"internal/pages/home_options", "internal/compute/pagefig/optiontiles.go"}

func TestIncomeUsersJudgeNoCurrencyOrDay(t *testing.T) {
	t.Parallel()
	root := repoRoot(t)
	for _, rel := range incomeUsers {
		files := []string{filepath.Join(root, rel)}
		if !strings.HasSuffix(rel, ".go") {
			m, err := filepath.Glob(filepath.Join(root, rel, "*.go"))
			if err != nil {
				t.Fatal(err)
			}
			files = m
		}
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			checkNoJudgement(t, f)
		}
	}
}

func checkNoJudgement(t *testing.T, file string) {
	t.Helper()
	fset := token.NewFileSet()
	af, err := parser.ParseFile(fset, file, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	ast.Inspect(af, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.SelectorExpr:
			if x.Sel.Name == "OpenedOn" || x.Sel.Name == "ClosedOn" {
				t.Errorf("%s: %s reads %s: the opening and closing day belong to the income definition", fset.Position(x.Pos()), file, x.Sel.Name)
			}
		case *ast.BinaryExpr:
			if x.Op == token.EQL || x.Op == token.NEQ {
				for _, side := range []ast.Expr{x.X, x.Y} {
					if mentionsCurrency(side) {
						t.Errorf("%s: a currency is compared here: the currency belongs to the income definition", fset.Position(x.Pos()))
					}
				}
			}
		}
		return true
	})
}

func mentionsCurrency(e ast.Expr) bool {
	switch v := e.(type) {
	case *ast.SelectorExpr:
		return v.Sel.Name == "Currency"
	case *ast.BasicLit:
		return v.Kind == token.STRING && (v.Value == `"USD"` || v.Value == `"JPY"`)
	}
	return false
}

// A6: exactly one definition of the option income.
func TestOptionIncomeDefinitionHasOneSource(t *testing.T) {
	t.Parallel()
	cmd := exec.CommandContext(t.Context(), "git", "grep", "-n", "-E", "type OptionIncomeDefinition", "--", "internal", ":!*_test.go")
	cmd.Dir = repoRoot(t)
	out, _ := cmd.Output() // exit 1 means no match; the count below fails then
	if n := strings.Count(strings.TrimSpace(string(out)), "\n") + 1; strings.TrimSpace(string(out)) == "" || n != 1 {
		t.Fatalf("want one definition, got:\n%s", out)
	}
}
