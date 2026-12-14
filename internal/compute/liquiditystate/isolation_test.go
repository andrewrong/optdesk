package liquiditystate_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestPutDecisionDoesNotImportLiquidityState: the sell-put computations (candidates, tiers,
// shortlist, the option packages of compute, strategy) and the option pages never import the
// liquidity state packages; the state is background only (docs/design/liquidity-view.md).
func TestPutDecisionDoesNotImportLiquidityState(t *testing.T) {
	t.Parallel()
	// covers: A5
	root := filepath.Join("..", "..", "..") // the module root
	globs := []string{"internal/compute/option*", "internal/compute/buyprice*", "internal/compute/spreadlegs*",
		"internal/strategy", "internal/pages/option_*", "internal/pages/home_options", "internal/pages/candidate_text"}
	scanned := 0
	for _, g := range globs {
		dirs, err := filepath.Glob(filepath.Join(root, g))
		if err != nil || len(dirs) == 0 {
			t.Fatalf("glob %s: %v, %d matches", g, err, len(dirs))
		}
		for _, dir := range dirs {
			err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
					return err
				}
				f, perr := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
				if perr != nil {
					return perr
				}
				scanned++
				for _, im := range f.Imports {
					p, _ := strconv.Unquote(im.Path.Value)
					if strings.Contains(p, "/internal/compute/liquiditystate") {
						t.Errorf("%s imports %q", path, p)
					}
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	if scanned < 20 {
		t.Fatalf("only %d files scanned; the globs lost their targets", scanned)
	}
}
