package completeness_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// owned are the type names whose definition lives only in this package (docs/GLOSSARY.md, "Data completeness").
var owned = map[string]bool{
	"ObservationDay": true, "ValidValue": true, "AccountScope": true, "ZoneName": true,
}

func declared(t *testing.T, root string) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		f, perr := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if perr != nil {
			t.Fatalf("parse %s: %v", path, perr)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if ts, ok := n.(*ast.TypeSpec); ok && owned[ts.Name.Name] {
				out[ts.Name.Name] = append(out[ts.Name.Name], filepath.ToSlash(path))
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	return out
}

func TestSingleDefinition(t *testing.T) {
	t.Parallel()
	found := map[string][]string{}
	for _, root := range []string{"../..", "../../../cmd"} {
		for name, paths := range declared(t, root) {
			found[name] = append(found[name], paths...)
		}
	}
	for name := range owned {
		paths := found[name]
		if len(paths) != 1 || !strings.Contains(paths[0], "completeness/types.go") {
			t.Errorf("type %s must be defined once, in completeness/types.go; found %v", name, paths)
		}
	}
}
