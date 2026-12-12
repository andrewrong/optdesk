package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// covers: A1
func TestJobsRowDependsOnRunner(t *testing.T) {
	t.Parallel()
	text, err := os.ReadFile(filepath.Join("..", "..", "docs", "design", "modules.md"))
	if err != nil {
		t.Fatal(err)
	}
	rows, err := parseModules(string(text))
	if err != nil {
		t.Fatal(err)
	}
	deps := map[string][]string{}
	for _, r := range rows {
		deps[r.name] = r.depends
	}
	if !slices.Contains(deps["jobs"], "runner") {
		t.Errorf("jobs depends %v, want runner among them", deps["jobs"])
	}
	seen := map[string]bool{}
	var walk func(string)
	walk = func(n string) {
		for _, d := range deps[n] {
			if !seen[d] {
				seen[d] = true
				walk(d)
			}
		}
	}
	walk("runner")
	if seen["jobs"] {
		t.Errorf("runner depends on jobs (transitively): %v", seen)
	}
}
