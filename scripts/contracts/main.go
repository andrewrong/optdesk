// Command contracts derives the contract changes of a change (base...HEAD under
// contracts/schemas, contracts/datasets and contracts/proto) per contract id, writes
// them as a markdown summary, and, when the pull request body carries a "Contracts:"
// line, fails if that line disagrees with the derived result. A body without the
// line is not an error.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var contractDirs = []string{"contracts/schemas", "contracts/datasets", "contracts/proto"}

// Kinds of change of one contract id.
const (
	kindNew      = "new"
	kindChanged  = "changed"
	kindAdditive = "additive"
	kindRetired  = "retired"
)

// change is one file of the diff: its status letter (A, M, D) and, for M, the
// number of deleted lines.
type change struct {
	Path    string
	Status  byte
	Deleted int
}

// Entry is the derived (or declared) change of one contract id.
type Entry struct {
	ID      string
	Version string // "r1", "v2" or "" when unknown
	Kind    string
	Prev    string // previous version of a new version, when one exists
}

var verRE = regexp.MustCompile(`^(.+)\.([rv][0-9]+)$`)

// contractOf maps a contract file to its id and version; ok is false for files that
// define no contract revision (carryover.sha256, README and the like).
func contractOf(p string) (id, version string, ok bool) {
	switch {
	case strings.HasPrefix(p, "contracts/schemas/"), strings.HasPrefix(p, "contracts/datasets/"):
		name := path.Base(p)
		if !strings.HasSuffix(name, ".json") {
			return "", "", false
		}
		m := verRE.FindStringSubmatch(strings.TrimSuffix(name, ".json"))
		if m == nil {
			return "", "", false
		}
		return m[1], m[2], true
	case strings.HasPrefix(p, "contracts/proto/") && strings.HasSuffix(p, ".proto"):
		rel := strings.TrimSuffix(strings.TrimPrefix(p, "contracts/proto/"), ".proto")
		return strings.ReplaceAll(rel, "/", "."), "", true
	}
	return "", "", false
}

func versionNum(v string) int {
	n, _ := strconv.Atoi(strings.TrimLeft(v, "rv"))
	return n
}

// Derive turns the file changes into one entry per contract id and version. tree is
// every file of HEAD, used to find the earlier version a new version follows.
func Derive(changes []change, tree []string) []Entry {
	have := map[string][]string{} // id -> versions in HEAD
	for _, f := range tree {
		if id, v, ok := contractOf(f); ok && v != "" {
			have[id] = append(have[id], v)
		}
	}
	var out []Entry
	for _, c := range changes {
		id, v, ok := contractOf(c.Path)
		if !ok {
			continue
		}
		e := Entry{ID: id, Version: v}
		switch {
		case c.Status == 'D':
			e.Kind = kindRetired
		case c.Status == 'A':
			e.Kind = kindNew
			e.Prev = prevVersion(have[id], v)
		case v == "" && c.Deleted == 0:
			e.Kind = kindAdditive
		default:
			e.Kind = kindChanged
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ID != out[j].ID {
			return out[i].ID < out[j].ID
		}
		return versionNum(out[i].Version) < versionNum(out[j].Version)
	})
	return out
}

func prevVersion(versions []string, v string) string {
	prev, best := "", 0
	for _, o := range versions {
		if n := versionNum(o); n < versionNum(v) && n > best {
			prev, best = o, n
		}
	}
	return prev
}

func (e Entry) String() string {
	switch {
	case e.Kind == kindNew && e.Prev != "":
		return fmt.Sprintf("%s %s->%s", e.ID, e.Prev, e.Version)
	case e.Kind == kindNew && e.Version != "":
		return fmt.Sprintf("%s %s (new)", e.ID, e.Version)
	case e.Kind == kindNew:
		return e.ID + " (new)"
	case e.Version == "":
		return fmt.Sprintf("%s %s", e.ID, e.Kind)
	}
	return fmt.Sprintf("%s %s %s", e.ID, e.Version, e.Kind)
}

// Ignored returns the changed files under the contract directories that define no
// contract revision (carryover.sha256, READMEs). They are deliberately left out of
// the derived entries: a declared "Contracts:" line names contract ids, and such a
// file has none. Summary lists them so a reader sees they were changed.
func Ignored(changes []change) []string {
	var out []string
	for _, c := range changes {
		if _, _, ok := contractOf(c.Path); !ok {
			out = append(out, c.Path)
		}
	}
	sort.Strings(out)
	return out
}

// Summary renders the derived entries, and the ignored files, as markdown.
func Summary(entries []Entry, ignored []string) string {
	var b strings.Builder
	b.WriteString("### Contracts derived from the diff\n\n")
	if len(entries) == 0 {
		b.WriteString("No contract change under contracts/schemas, contracts/datasets or contracts/proto (`Contracts: unchanged`).\n")
	} else {
		writeTable(&b, entries)
	}
	if len(ignored) > 0 {
		b.WriteString("\nChanged files under the contract directories that define no contract version (not part of the derived result):\n\n")
		for _, f := range ignored {
			fmt.Fprintf(&b, "- `%s`\n", f)
		}
	}
	return b.String()
}

func writeTable(b *strings.Builder, entries []Entry) {
	b.WriteString("| contract | version | change |\n|---|---|---|\n")
	for _, e := range entries {
		kind := e.Kind
		if e.Prev != "" {
			kind = "new (follows " + e.Prev + ")"
		}
		fmt.Fprintf(b, "| `%s` | %s | %s |\n", e.ID, e.Version, kind)
	}
}

var (
	bodyLineRE  = regexp.MustCompile(`^Contracts: (.*)$`)
	bodyEntryRE = regexp.MustCompile(`^([A-Za-z0-9_.-]+?)(?: ` +
		`([rv][0-9]+)->([rv][0-9]+)| ([rv][0-9]+) \(new\)| \(new\)| ` +
		`([rv][0-9]+) amended before first consumer| ([rv][0-9]+) additive| ([rv][0-9]+) retired)$`)
)

// ParseBody returns the declared entries of the first "Contracts:" line of body.
// found is false when the body has no such line.
func ParseBody(body string) (entries []Entry, found bool, err error) {
	for l := range strings.SplitSeq(strings.ReplaceAll(body, "\r", ""), "\n") {
		m := bodyLineRE.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		text, _, _ := strings.Cut(m[1], ";")
		text = strings.TrimSpace(text)
		if text == "unchanged" {
			return nil, true, nil
		}
		for part := range strings.SplitSeq(text, ",") {
			e, perr := parseEntry(strings.TrimSpace(part))
			if perr != nil {
				return nil, true, perr
			}
			entries = append(entries, e)
		}
		return entries, true, nil
	}
	return nil, false, nil
}

func parseEntry(s string) (Entry, error) {
	m := bodyEntryRE.FindStringSubmatch(s)
	if m == nil {
		return Entry{}, fmt.Errorf("contracts entry %q is not "+
			"'<id> rN->rM', '<id> rN (new)', '<id> vN amended before first consumer', '<id> vN additive' or '<id> vN retired'", s)
	}
	e := Entry{ID: m[1]}
	switch {
	case m[2] != "":
		e.Kind, e.Prev, e.Version = kindNew, m[2], m[3]
	case m[4] != "":
		e.Kind, e.Version = kindNew, m[4]
	case strings.HasSuffix(s, "(new)"):
		e.Kind = kindNew
	case m[5] != "":
		e.Kind, e.Version = kindChanged, m[5]
	case m[6] != "":
		e.Kind, e.Version = kindAdditive, m[6]
	default:
		e.Kind, e.Version = kindRetired, m[7]
	}
	return e, nil
}

// stripVersion splits "page.x.v2" into "page.x" and "v2"; ver is "" when id
// carries no version suffix.
func stripVersion(id string) (base, ver string) {
	if m := verRE.FindStringSubmatch(id); m != nil {
		return m[1], m[2]
	}
	return id, ""
}

var protoVerRE = regexp.MustCompile(`^v[0-9]+$`)

// protoVersion returns the package version of a proto id ("v1" for
// "ibkr.v1.resolve"), or "" when the id has none.
func protoVersion(id string) string {
	for seg := range strings.SplitSeq(id, ".") {
		if protoVerRE.MatchString(seg) {
			return seg
		}
	}
	return ""
}

// idMatches reports whether a declared entry names the derived contract. A proto
// entry (derived Version "") is also named by any of its package prefixes, such as
// ibkr.v1 for ibkr.v1.resolve; a schema or dataset entry only by its exact id
// (optionally written with its version suffix, page.x.v1).
func idMatches(decl, der Entry) bool {
	if der.Version == "" {
		return decl.ID == der.ID || strings.HasPrefix(der.ID, decl.ID+".")
	}
	if decl.ID == der.ID {
		return true
	}
	base, ver := stripVersion(decl.ID)
	return base == der.ID && ver == der.Version
}

// versionMatches reports whether the versions of both sides agree wherever both
// are known: the version itself, and for a new version the one it follows.
func versionMatches(decl, der Entry) bool {
	if der.Version == "" {
		pv := protoVersion(der.ID)
		return decl.Version == "" || pv == "" || decl.Version == pv
	}
	if decl.Version == "" {
		return true
	}
	if decl.Version != der.Version {
		return false
	}
	return der.Kind != kindNew || decl.Prev == der.Prev
}

// covers reports whether a declared entry accounts for a derived one: the same id,
// the same version where both sides know it, and the same kind, where "amended"
// also covers an additive proto change.
func covers(decl, der Entry) bool {
	if !idMatches(decl, der) || !versionMatches(decl, der) {
		return false
	}
	if decl.Kind == der.Kind {
		return true
	}
	return decl.Kind == kindChanged && der.Kind == kindAdditive
}

// Compare returns one line per disagreement between declared and derived entries.
func Compare(declared, derived []Entry) []string {
	var diff []string
	for _, d := range derived {
		if !anyCovers(declared, d, false) {
			diff = append(diff, fmt.Sprintf("derived but not declared: %s", d))
		}
	}
	for _, d := range declared {
		if !anyCovers(derived, d, true) {
			diff = append(diff, fmt.Sprintf("declared but not derived: %s", d))
		}
	}
	return diff
}

func anyCovers(list []Entry, e Entry, declIsE bool) bool {
	for _, o := range list {
		if declIsE && covers(e, o) || !declIsE && covers(o, e) {
			return true
		}
	}
	return false
}

func git(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return string(out), nil
}

// collect reads the changed contract files of base...HEAD and the HEAD tree.
func collect(ctx context.Context, base string) ([]change, []string, error) {
	rng := base + "...HEAD"
	status, err := git(ctx, append([]string{"diff", "--name-status", "--no-renames", rng, "--"}, contractDirs...)...)
	if err != nil {
		return nil, nil, err
	}
	nums, err := git(ctx, append([]string{"diff", "--numstat", "--no-renames", rng, "--"}, contractDirs...)...)
	if err != nil {
		return nil, nil, err
	}
	tree, err := git(ctx, append([]string{"ls-tree", "-r", "--name-only", "HEAD", "--"}, contractDirs...)...)
	if err != nil {
		return nil, nil, err
	}
	return parseChanges(status, nums), strings.Fields(tree), nil
}

func parseChanges(nameStatus, numstat string) []change {
	deleted := map[string]int{}
	for l := range strings.SplitSeq(numstat, "\n") {
		f := strings.Split(l, "\t")
		if len(f) == 3 {
			n, _ := strconv.Atoi(f[1])
			deleted[f[2]] = n
		}
	}
	var out []change
	for l := range strings.SplitSeq(nameStatus, "\n") {
		f := strings.SplitN(l, "\t", 2)
		if len(f) != 2 || f[0] == "" {
			continue
		}
		out = append(out, change{Path: f[1], Status: f[0][0], Deleted: deleted[f[1]]})
	}
	return out
}

func run(ctx context.Context, base, body, summaryPath string, stdout, stderr io.Writer) error {
	changes, tree, err := collect(ctx, base)
	if err != nil {
		return err
	}
	derived := Derive(changes, tree)
	md := Summary(derived, Ignored(changes))
	fmt.Fprint(stdout, md)
	if summaryPath != "" {
		f, oerr := os.OpenFile(summaryPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if oerr != nil {
			return fmt.Errorf("open summary: %w", oerr)
		}
		defer f.Close()
		if _, werr := fmt.Fprintln(f, md); werr != nil {
			return fmt.Errorf("write summary: %w", werr)
		}
	}
	declared, found, err := ParseBody(body)
	if err != nil {
		return err
	}
	if !found {
		return nil
	}
	diff := Compare(declared, derived)
	if len(diff) == 0 {
		return nil
	}
	for _, d := range diff {
		fmt.Fprintln(stderr, d)
	}
	return errors.New("the Contracts line of the pull request body disagrees with the diff; fix the line or drop it")
}

// Render formats derived entries as the "Contracts:" body line ParseBody accepts.
// A proto entry has no version of its own; the package version of its id stands in.
func Render(entries []Entry) string {
	if len(entries) == 0 {
		return "Contracts: unchanged"
	}
	parts := make([]string, len(entries))
	for i, e := range entries {
		parts[i] = renderEntry(e)
	}
	return "Contracts: " + strings.Join(parts, ", ")
}

func renderEntry(e Entry) string {
	v := e.Version
	if v == "" {
		v = protoVersion(e.ID)
	}
	switch e.Kind {
	case kindChanged:
		return fmt.Sprintf("%s %s amended before first consumer", e.ID, v)
	case kindAdditive:
		return fmt.Sprintf("%s %s additive", e.ID, v)
	case kindRetired:
		return fmt.Sprintf("%s %s retired", e.ID, v)
	}
	return e.String()
}

// runDerive prints the one "Contracts:" line derived from base...HEAD.
func runDerive(ctx context.Context, base string, stdout io.Writer) error {
	changes, tree, err := collect(ctx, base)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(stdout, Render(Derive(changes, tree)))
	return err
}

func main() {
	base := flag.String("base", "", "base revision (the pull request base sha)")
	bodyEnv := flag.String("body-env", "PR_BODY", "environment variable holding the pull request body")
	summary := flag.String("summary", os.Getenv("GITHUB_STEP_SUMMARY"), "file the markdown summary is appended to")
	derive := flag.Bool("derive", false, "print the derived Contracts line only; base defaults to origin/$FOREMAN_PR_BASE")
	flag.Parse()
	if *derive && *base == "" && os.Getenv("FOREMAN_PR_BASE") != "" {
		*base = "origin/" + os.Getenv("FOREMAN_PR_BASE")
	}
	if *base == "" {
		fmt.Fprintln(os.Stderr, "contracts: -base is required")
		os.Exit(2)
	}
	if *derive {
		if err := runDerive(context.Background(), *base, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "contracts:", err)
			os.Exit(1)
		}
		return
	}
	if err := run(context.Background(), *base, os.Getenv(*bodyEnv), *summary, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "contracts:", err)
		os.Exit(1)
	}
}
