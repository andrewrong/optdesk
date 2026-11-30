package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDerive(t *testing.T) {
	t.Parallel()
	tree := []string{"contracts/datasets/obs.price_bar.r1.json", "contracts/datasets/obs.price_bar.r2.json"}
	tests := []struct {
		name string
		in   []change
		want []string
	}{
		{"none", []change{{Path: "contracts/schemas/carryover.sha256", Status: 'M'}}, nil},
		{"new record", []change{{Path: "contracts/datasets/a.b.r1.json", Status: 'A'}}, []string{"a.b r1 (new)"}},
		{"bump", []change{{Path: "contracts/datasets/obs.price_bar.r2.json", Status: 'A'}}, []string{"obs.price_bar r1->r2"}},
		{"amended", []change{{Path: "contracts/schemas/page.x.v1.json", Status: 'M', Deleted: 2}}, []string{"page.x v1 changed"}},
		{"retired", []change{{Path: "contracts/schemas/page.x.v1.json", Status: 'D'}}, []string{"page.x v1 retired"}},
		{"proto additive", []change{{Path: "contracts/proto/ibkr/v1/resolve.proto", Status: 'M'}}, []string{"ibkr.v1.resolve additive"}},
		{"proto changed", []change{{Path: "contracts/proto/ibkr/v1/resolve.proto", Status: 'M', Deleted: 1}}, []string{"ibkr.v1.resolve changed"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var got []string
			for _, e := range Derive(tc.in, tree) {
				got = append(got, e.String())
			}
			if strings.Join(got, "|") != strings.Join(tc.want, "|") {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCompare(t *testing.T) {
	t.Parallel()
	derived := []Entry{
		{ID: "page.x", Version: "v1", Kind: kindChanged},
		{ID: "ibkr.v1.resolve", Kind: kindAdditive},
		{ID: "obs.price_bar", Version: "r3", Kind: kindNew, Prev: "r2"},
	}
	tests := []struct {
		name string
		body string
		diff int
	}{
		{"match", "Contracts: page.x v1 amended before first consumer, ibkr.v1 v1 additive, obs.price_bar r2->r3; note", 0},
		{"proto full id", "Contracts: page.x v1 amended before first consumer, ibkr.v1.resolve v1 additive, obs.price_bar r2->r3", 0},
		{"missing", "Contracts: page.x v1 amended before first consumer, obs.price_bar r2->r3", 1},
		{"unchanged but changed", "Contracts: unchanged", 3},
		{"extra", "Contracts: page.x v1 amended before first consumer, ibkr.v1 v1 additive, obs.price_bar r2->r3, page.y v1 retired", 1},
		{"wrong kind", "Contracts: page.x v1 additive, ibkr.v1 v1 additive, obs.price_bar r2->r3", 2},
		{"wrong versions", "Contracts: obs.price_bar r1->r2, page.x v7 amended before first consumer, ibkr.v1 v1 additive", 4},
		{"wrong prev", "Contracts: obs.price_bar r3 (new), page.x v1 amended before first consumer, ibkr.v1 v1 additive", 2},
		{"wrong proto version", "Contracts: page.x v1 amended before first consumer, ibkr.v1 v2 additive, obs.price_bar r2->r3", 2},
		{"schema short prefix", "Contracts: page v1 amended before first consumer, ibkr.v1 v1 additive, obs.price_bar r2->r3", 2},
		{"dataset short prefix", "Contracts: page.x v1 amended before first consumer, ibkr.v1 v1 additive, obs r2->r3", 2},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			decl, found, err := ParseBody("text\r\n" + tc.body + "\r\n")
			if err != nil || !found {
				t.Fatalf("parse: %v %v", found, err)
			}
			if got := Compare(decl, derived); len(got) != tc.diff {
				t.Fatalf("got %v, want %d differences", got, tc.diff)
			}
		})
	}
}

func TestSummaryListsIgnored(t *testing.T) {
	t.Parallel()
	changes := []change{{Path: "contracts/schemas/carryover.sha256", Status: 'M'}}
	got := Summary(Derive(changes, nil), Ignored(changes))
	for _, want := range []string{"Contracts: unchanged", "`contracts/schemas/carryover.sha256`"} {
		if !strings.Contains(got, want) {
			t.Fatalf("summary %q lacks %q", got, want)
		}
	}
	if got := Summary(nil, nil); strings.Contains(got, "define no contract version") {
		t.Fatalf("summary without ignored files lists them: %q", got)
	}
}

func TestParseBody(t *testing.T) {
	t.Parallel()
	if _, found, err := ParseBody("no line here"); found || err != nil {
		t.Fatalf("found=%v err=%v", found, err)
	}
	if _, _, err := ParseBody("Contracts: nonsense"); err == nil {
		t.Fatal("want error for a malformed line")
	}
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestRun(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	write := func(rel, s string) {
		t.Helper()
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("contracts/datasets/a.b.r1.json", "{}\n")
	write("README.md", "x\n")
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-qm", "base")
	gitIn(t, dir, "tag", "base")
	t.Chdir(dir)

	write("README.md", "y\n")
	gitIn(t, dir, "commit", "-qam", "docs only")
	runIt := func(body, summary string) (string, error) {
		var out, errb bytes.Buffer
		err := run(context.Background(), "base", body, summary, &out, &errb)
		return out.String() + errb.String(), err
	}
	if _, err := runIt("", ""); err != nil {
		t.Fatalf("A1: no contract change, no line: %v", err)
	}

	write("contracts/datasets/a.b.r2.json", "{}\n")
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-qm", "contract")
	sum := filepath.Join(t.TempDir(), "summary.md")
	if _, err := runIt("no line", sum); err != nil {
		t.Fatalf("A2: %v", err)
	}
	b, err := os.ReadFile(sum)
	if err != nil || !strings.Contains(string(b), "a.b") {
		t.Fatalf("summary %q err %v", b, err)
	}
	if out, err := runIt("Contracts: a.b r1->r2", ""); err != nil {
		t.Fatalf("matching line: %v %s", err, out)
	}
	out, err := runIt("Contracts: unchanged", "")
	if err == nil || !strings.Contains(out, "derived but not declared: a.b r1->r2") {
		t.Fatalf("A3: err=%v out=%s", err, out)
	}
}
