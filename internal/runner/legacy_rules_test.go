package runner_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

func TestNoLegacyRuleInterfaces(t *testing.T) {
	t.Parallel()
	// covers: A2
	f, err := parser.ParseFile(token.NewFileSet(), "api.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	gone := map[string]bool{"Scheduled": true, "Repeated": true, "Windowed": true, "Bounded": true, "RestartSensitive": true, "Dependent": true}
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, s := range g.Specs {
			if ts, ok := s.(*ast.TypeSpec); ok && gone[ts.Name.Name] {
				if _, isIface := ts.Type.(*ast.InterfaceType); isIface {
					t.Errorf("api.go still declares interface %s", ts.Name.Name)
				}
			}
		}
	}
}
