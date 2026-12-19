package main

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// excludeList returns the entries of the exclude section of a generated .go-arch-lint.yml.
func excludeList(yml string) []string {
	var out []string
	in := false
	for line := range strings.SplitSeq(yml, "\n") {
		switch {
		case line == "exclude:":
			in = true
		case in && strings.HasPrefix(line, "  - "):
			out = append(out, strings.TrimPrefix(line, "  - "))
		case in:
			return out
		}
	}
	return out
}

func TestArchExcludesNodeModulesAndWeb(t *testing.T) {
	t.Parallel()
	// covers: A1
	for name, dirs := range map[string][]string{"none": nil, "both": {"node_modules", "web"}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			for _, d := range dirs {
				write(t, filepath.Join(root, d, "x.go"), "package x\n")
			}
			_, yml, err := generate(modulesText(t), root)
			if err != nil {
				t.Fatal(err)
			}
			got := excludeList(string(yml))
			for _, want := range []string{"node_modules", "web"} {
				if !slices.Contains(got, want) {
					t.Errorf("exclude lacks %s: %v", want, got)
				}
			}
		})
	}
}

func TestArchKeepsDerivedExcludes(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, filepath.Join(root, "tools", "b", "x.go"), "package b\n")
	write(t, filepath.Join(root, "tools", "a", "x.go"), "package a\n")
	_, yml, err := generate(modulesText(t), root)
	if err != nil {
		t.Fatal(err)
	}
	got := excludeList(string(yml))
	if len(got) < 2 || got[0] != "tools/a" || got[1] != "tools/b" {
		t.Fatalf("derived excludes changed or reordered: %v", got)
	}
	if !strings.Contains(string(yml), "\ncomponents:\n") {
		t.Fatal("components section missing")
	}
}
