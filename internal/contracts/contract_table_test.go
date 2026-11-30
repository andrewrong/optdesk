package contracts_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"regexp/syntax"
	"sort"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// This file holds the generic contract checks that every schema shares, as one table-driven scan over every
// file of contracts/schemas and contracts/datasets:
//
//	valid     the instance validates (or, for an expected-failure fixture, does not);
//	required  deleting any one top-level required field of a valid instance is rejected;
//	unknown   the root has additionalProperties=false, and an added unknown field is rejected.
//
// The instances are the fixtures of web/fixtures, web/fixtures/v3 and contracts/fixtures, plus for every schema
// file the smallest instance built from its required lists (minimal), so a schema without a fixture is covered too.
// Nested objects are not checked here. Business assertions stay in the per-schema tests.

const datasetsDir = "../../contracts/datasets"
const contractFixturesDir = "../../contracts/fixtures"

// notCovered names the schema files that get no row, with the reason. Every other file of contracts/schemas and
// contracts/datasets must have at least one row, or TestContractTable fails.
var notCovered = map[string]string{
	"schemas/common.v1.json": "definitions only ($defs referenced by the v1 pages); no instance of its own",
	"schemas/common.v2.json": "definitions only ($defs referenced by the v2 and v3 pages); no instance of its own",
}

// minimalFixes adjusts the minimal instance of a file where the required lists alone do not make a valid
// instance: minimal builds equal array items (uniqueItems) and does not read allOf.
var minimalFixes = map[string]func(m map[string]any){
	"schemas/page.market_state_page.v1.json": distinctQuadrants,
	"schemas/page.market_state_page.v2.json": distinctQuadrants,
	"schemas/page.option_tracking_page.v1.json": func(m map[string]any) {
		// allOf/oneOf: an account with no gap must carry a table, or have only a gap
		acct := m["accounts"].([]any)[0].(map[string]any)
		acct["open"], acct["recent"], acct["recon"] = nil, nil, nil
	},
}

// distinctQuadrants gives the four quadrants of sectors.rotation_axes their four distinct ids.
func distinctQuadrants(m map[string]any) {
	axes := m["sectors"].(map[string]any)["rotation_axes"].(map[string]any)
	for i, id := range []string{"leading", "weakening", "lagging", "improving"} {
		axes["quadrants"].([]any)[i].(map[string]any)["id"] = id
	}
}

// notInstance reports whether a page.* file of contracts/fixtures is a builder input or a side file of a test,
// not an instance of the schema its name starts with.
func notInstance(base string) bool {
	for _, k := range []string{
		".input.", "-input.", ".cross.", ".datacheck.", ".gateways.", ".gatewaysince.",
		".pepb.", ".choices.", ".terms.", ".off-session.", ".result.", ".follow.",
	} {
		if strings.Contains(base, k) {
			return true
		}
	}
	return false
}

// otherFixtures names the files of contracts/fixtures that are neither page.* nor dataset fixtures.
var otherFixtures = map[string]string{
	"underlyings.follow.json": "input of the underlyings follow test, no schema of its own",
}

// datasetFile splits a dataset file name <dataset>.<rN>.json.
var datasetFile = regexp.MustCompile(`^(.*)\.(r\d+)\.json$`)

// contractCase is one row of the table: one instance and the schema file it is checked against.
type contractCase struct {
	name    string
	file    string // "schemas/<file>" or "datasets/<file>"
	inst    any    // the decoded instance
	mustBad bool   // an expected-failure fixture
}

// compileDatasetFile compiles contracts/datasets/<file> as it is named, whatever revision that is.
func compileDatasetFile(t *testing.T, file string) *jsonschema.Schema {
	t.Helper()
	doc := decodeInstance(t, filepath.Join(datasetsDir, file))
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	if err := c.AddResource(file, doc); err != nil {
		t.Fatal(err)
	}
	s, err := c.Compile(file)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// compileCase compiles the schema file of a row; key is "schemas/<file>" or "datasets/<file>".
func compileCase(t *testing.T, key string) *jsonschema.Schema {
	t.Helper()
	dir, file, _ := strings.Cut(key, "/")
	if dir == "datasets" {
		return compileDatasetFile(t, file)
	}
	return compilePageV2(t, file)
}

func dirOf(key string) (dir, file string) {
	d, file, _ := strings.Cut(key, "/")
	if d == "datasets" {
		return datasetsDir, file
	}
	return schemasDir, file
}

// rootObject returns the object schema at the root of a schema file, following a root $ref.
func rootObject(t *testing.T, key string) map[string]any {
	t.Helper()
	dir, file := dirOf(key)
	raw := readRaw(t, dir, file)
	for range 8 {
		ref, ok := raw["$ref"].(string)
		if !ok {
			break
		}
		raw, file = follow(t, dir, file, ref)
	}
	return raw
}

func decodeInstance(t *testing.T, path string) any {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	v, err := jsonschema.UnmarshalJSON(strings.NewReader(string(b)))
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return v
}

func jsonFiles(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ents {
		n := e.Name()
		if !e.IsDir() && strings.HasSuffix(n, ".json") && !strings.HasPrefix(n, "MANIFEST") {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// schemaKeys lists every file of contracts/schemas and contracts/datasets as "schemas/<f>" or "datasets/<f>".
func schemaKeys(t *testing.T) []string {
	t.Helper()
	var keys []string
	for _, f := range jsonFiles(t, schemasDir) {
		keys = append(keys, "schemas/"+f)
	}
	for _, f := range jsonFiles(t, datasetsDir) {
		keys = append(keys, "datasets/"+f)
	}
	return keys
}

// sampleOf returns the shortest string the regular expression matches, preferring letters and digits.
func sampleOf(t *testing.T, pattern string) string {
	t.Helper()
	re, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		t.Fatalf("pattern %s: %v", pattern, err)
	}
	var b strings.Builder
	var gen func(re *syntax.Regexp)
	gen = func(re *syntax.Regexp) {
		switch re.Op {
		case syntax.OpLiteral:
			b.WriteString(string(re.Rune))
		case syntax.OpCharClass:
			b.WriteRune(pickRune(re.Rune))
		case syntax.OpAnyChar, syntax.OpAnyCharNotNL:
			b.WriteByte('a')
		case syntax.OpCapture:
			gen(re.Sub[0])
		case syntax.OpConcat:
			for _, s := range re.Sub {
				gen(s)
			}
		case syntax.OpAlternate:
			gen(re.Sub[0])
		case syntax.OpPlus:
			gen(re.Sub[0])
		case syntax.OpRepeat:
			for range re.Min {
				gen(re.Sub[0])
			}
		case syntax.OpNoMatch, syntax.OpEmptyMatch, syntax.OpBeginLine, syntax.OpEndLine, syntax.OpBeginText,
			syntax.OpEndText, syntax.OpWordBoundary, syntax.OpNoWordBoundary, syntax.OpStar, syntax.OpQuest:
			// matches the empty string at the shortest; nothing to write
		}
	}
	gen(re)
	if !regexp.MustCompile(pattern).MatchString(b.String()) {
		t.Fatalf("no sample for pattern %s (built %q)", pattern, b.String())
	}
	return b.String()
}

// pickRune picks a rune of a character class (pairs of lo, hi), preferring a, A, 1, then any printable rune.
func pickRune(ranges []rune) rune {
	for _, want := range []rune{'a', 'A', '1', '0'} {
		for i := 0; i+1 < len(ranges); i += 2 {
			if ranges[i] <= want && want <= ranges[i+1] {
				return want
			}
		}
	}
	for i := 0; i+1 < len(ranges); i += 2 {
		for r := ranges[i]; r <= ranges[i+1] && r < ranges[i]+256; r++ {
			if unicode.IsPrint(r) && r != ' ' {
				return r
			}
		}
	}
	return ranges[0]
}

// patternSamples maps every pattern of the schema files to a value it matches: the samples of minimal_test.go
// where one exists (they are real dates), otherwise the shortest match.
func patternSamples(t *testing.T) map[string]string {
	t.Helper()
	found := map[string]bool{}
	for _, key := range schemaKeys(t) {
		dir, file := dirOf(key)
		collectPatterns(readRaw(t, dir, file), found)
	}
	out := map[string]string{}
	for p := range found {
		if v, ok := selfCheckSamples[p]; ok {
			out[p] = v
			continue
		}
		out[p] = sampleOf(t, p)
	}
	return out
}

func contractCases(t *testing.T) []contractCase {
	t.Helper()
	var cases []contractCase

	// web/fixtures/<dir>/*.json and web/fixtures/v3/<dir>/*.json
	addWeb := func(root string, table map[string]string, prefix string) {
		for dir, schemaFile := range table {
			for _, n := range jsonFiles(t, filepath.Join(root, dir)) {
				cases = append(cases, contractCase{
					name:    prefix + dir + "/" + n,
					file:    "schemas/" + schemaFile,
					inst:    decodeInstance(t, filepath.Join(root, dir, n)),
					mustBad: n == "bad-version.json",
				})
			}
		}
	}
	addWeb(fixturesDir, fixtureSchema, "web/")
	addWeb(fixturesV3Dir, fixtureSchemaV3, "web/v3/")

	// contracts/fixtures: page.<name>.vN.<variant>.json against page.<name>.vN.json, and dataset records
	schemaFiles := jsonFiles(t, schemasDir)
	for _, n := range jsonFiles(t, contractFixturesDir) {
		base := strings.TrimSuffix(n, ".json")
		if strings.HasPrefix(n, "page.") {
			if notInstance(n) {
				continue
			}
			schemaFile := ""
			for _, sf := range schemaFiles {
				stem := strings.TrimSuffix(sf, ".json")
				if strings.HasPrefix(base, stem+".") && len(stem) > len(strings.TrimSuffix(schemaFile, ".json")) {
					schemaFile = sf
				}
			}
			if schemaFile == "" {
				t.Errorf("fixtures/%s: no schema file matches its name; add the schema or list it in notInstance", n)
				continue
			}
			cases = append(cases, contractCase{
				name:    "fixtures/" + n,
				file:    "schemas/" + schemaFile,
				inst:    decodeInstance(t, filepath.Join(contractFixturesDir, n)),
				mustBad: strings.HasSuffix(n, ".bad-version.json"),
			})
			continue
		}
		if _, ok := otherFixtures[n]; ok {
			continue
		}
		// dataset fixture: <dataset>.<rN>.json is an array of records of contracts/datasets/<dataset>.<rN>.json
		if m := datasetFile.FindStringSubmatch(n); m == nil {
			t.Errorf("fixtures/%s: neither page.*, nor <dataset>.<rN>.json, nor in otherFixtures", n)
			continue
		}
		if _, err := os.Stat(filepath.Join(datasetsDir, n)); err != nil {
			t.Errorf("fixtures/%s: no dataset schema contracts/datasets/%s", n, n)
			continue
		}
		recs, ok := decodeInstance(t, filepath.Join(contractFixturesDir, n)).([]any)
		if !ok {
			t.Errorf("fixtures/%s: a dataset fixture must be an array of records", n)
			continue
		}
		for i, r := range recs {
			cases = append(cases, contractCase{
				name: "datasets/" + n + "/" + strconv.Itoa(i),
				file: "datasets/" + n,
				inst: r,
			})
		}
	}

	// the smallest instance of every schema file, so that a file without a fixture still has a row
	samples := patternSamples(t)
	for _, key := range schemaKeys(t) {
		if _, skip := notCovered[key]; skip {
			continue
		}
		dir, file := dirOf(key)
		inst := cloneObject(t, minimal(t, dir, file, readRaw(t, dir, file), samples))
		if fix, ok := minimalFixes[key]; ok {
			fix(inst)
		}
		cases = append(cases, contractCase{
			name: "minimal/" + key,
			file: key,
			inst: toJSONValue(t, inst),
		})
	}
	return cases
}

// cloneObject returns a deep copy of an object instance.
func cloneObject(t *testing.T, v any) map[string]any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestContractTable(t *testing.T) {
	t.Parallel()
	cases := contractCases(t)
	checkCoverage(t, cases)
	roots := coveredRoots(t)
	for _, c := range cases {
		root := roots[c.file]
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			checkCase(t, c, root)
		})
	}
}

// checkCoverage: every schema file has a row or a reason in notCovered, and every listed file exists.
func checkCoverage(t *testing.T, cases []contractCase) {
	t.Helper()
	rows := map[string]int{}
	for _, c := range cases {
		rows[c.file]++
	}
	all := map[string]bool{}
	for _, key := range schemaKeys(t) {
		all[key] = true
		_, skip := notCovered[key]
		if rows[key] == 0 && !skip {
			t.Errorf("%s: no row in the contract table", key)
		}
		if rows[key] > 0 && skip {
			t.Errorf("%s: has rows but is listed in notCovered", key)
		}
	}
	for key := range notCovered {
		if !all[key] {
			t.Errorf("notCovered lists %s, which does not exist", key)
		}
	}
	for key := range minimalFixes {
		if !all[key] {
			t.Errorf("minimalFixes lists %s, which does not exist", key)
		}
	}
}

// coveredRoots returns the root object of every covered file. The root is an object with required fields and
// additionalProperties=false, so the required and unknown checks run for every row; a root that is not is reported.
func coveredRoots(t *testing.T) map[string]map[string]any {
	t.Helper()
	roots := map[string]map[string]any{}
	for _, key := range schemaKeys(t) {
		if _, skip := notCovered[key]; skip {
			continue
		}
		root := rootObject(t, key)
		if req, _ := root["required"].([]any); len(req) == 0 {
			t.Errorf("%s: the root has no required list", key)
		}
		if ap, ok := root["additionalProperties"].(bool); !ok || ap {
			t.Errorf("%s: the root does not set additionalProperties=false", key)
		}
		roots[key] = root
	}
	return roots
}

// checkCase runs the valid, required and unknown checks of one row.
func checkCase(t *testing.T, c contractCase, root map[string]any) {
	t.Helper()
	s := compileCase(t, c.file)
	err := s.Validate(c.inst)
	if c.mustBad {
		if err == nil {
			t.Fatal("expected-failure fixture validates")
		}
		return
	}
	if err != nil {
		t.Fatalf("instance must be valid against %s: %v", c.file, err)
	}
	obj, isObj := c.inst.(map[string]any)
	if !isObj {
		t.Fatalf("instance of %s is not an object", c.file)
	}
	req, _ := root["required"].([]any)
	for _, f := range req {
		field := f.(string)
		if _, present := obj[field]; !present {
			t.Errorf("required field %q is missing from a valid instance", field)
			continue
		}
		m := cloneObject(t, obj)
		delete(m, field)
		if s.Validate(toJSONValue(t, m)) == nil {
			t.Errorf("without required field %q the instance must be rejected", field)
		}
	}
	if ap, ok := root["additionalProperties"].(bool); ok && !ap {
		m := cloneObject(t, obj)
		m["contract_table_unknown_field"] = 1
		if s.Validate(toJSONValue(t, m)) == nil {
			t.Error("an unknown field must be rejected (additionalProperties=false)")
		}
	}
}
