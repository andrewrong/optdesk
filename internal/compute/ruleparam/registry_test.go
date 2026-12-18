package ruleparam

import (
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"unicode"

	"github.com/pelletier/go-toml/v2"

	"github.com/andrewrong/optdesk/internal/compute/settingsapi"
)

var _ settingsapi.NewRuleParamsFunc = New

var scopedKeys = []string{
	"short_put.us.min_dte", "short_put.us.max_dte", "short_put.us.max_spread", "short_put.us.put_delta_max",
	"short_put.jp.min_dte", "short_put.jp.max_dte", "short_put.jp.max_spread", "short_put.jp.put_delta_max",
}

// tomlText reads one params value of a job manifest as canonical text.
func tomlText(t *testing.T, file, key string) string {
	t.Helper()
	b, err := os.ReadFile("../../jobs/optioncandidates/" + file)
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Params map[string]any `toml:"params"`
	}
	if err := toml.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	switch v := m.Params[key].(type) {
	case int64:
		return strings.TrimSpace(strings.TrimLeft(toStr(v), "+"))
	case string:
		out, _ := canonical(v, true)
		return out
	}
	t.Fatalf("%s: no %s", file, key)
	return ""
}

func toStr(v int64) string {
	const digits = "0123456789"
	if v == 0 {
		return "0"
	}
	s := ""
	for ; v > 0; v /= 10 {
		s = string(digits[v%10]) + s
	}
	return s
}

// covers: A1
func TestRegistryScopedKeysMatchToml(t *testing.T) {
	t.Parallel()
	specs := New().Specs()
	var keys []string
	byKey := map[string]settingsapi.RuleParamSpec{}
	for _, s := range specs {
		keys = append(keys, s.Key)
		byKey[s.Key] = s
	}
	if !reflect.DeepEqual(keys, scopedKeys) {
		t.Fatalf("keys = %v", keys)
	}
	files := map[string]string{"us": "job.toml", "jp": "job_jp.toml"}
	for market, file := range files {
		for _, p := range []string{"min_dte", "max_dte", "max_spread"} {
			key := "short_put." + market + "." + p
			if got, want := byKey[key].Default, tomlText(t, file, p); got != want {
				t.Errorf("%s default %q, toml %q", key, got, want)
			}
		}
		if got := byKey["short_put."+market+".put_delta_max"].Default; got != "0.3" {
			t.Errorf("%s put_delta_max default %q", market, got)
		}
	}
	// legacy global keys are gone and Resolve drops a stored one
	if _, err := New().Normalize("min_dte", "21"); !errors.Is(err, ErrUnknownKey) {
		t.Errorf("legacy key: %v", err)
	}
	got := New().Resolve(map[string]string{"min_dte": "30", "short_put.us.min_dte": "25"})
	if len(got) != 8 || got["short_put.us.min_dte"] != "25" || got["short_put.jp.max_dte"] != "60" {
		t.Errorf("Resolve = %v", got)
	}
	if _, ok := got["min_dte"]; ok {
		t.Error("legacy key kept")
	}
}

// covers: A4
func TestDTEBoundsWithinFetchWindow(t *testing.T) {
	t.Parallel()
	p := New()
	cases := []struct {
		key, text string
		ok        bool
	}{
		{"short_put.us.min_dte", "15", true}, {"short_put.us.min_dte", "14", false},
		{"short_put.us.max_dte", "45", true}, {"short_put.us.max_dte", "46", false},
		{"short_put.us.max_dte", "14", false},
		{"short_put.jp.min_dte", "14", true}, {"short_put.jp.min_dte", "13", false},
		{"short_put.jp.max_dte", "75", true}, {"short_put.jp.max_dte", "76", false},
	}
	for _, c := range cases {
		_, err := p.Normalize(c.key, c.text)
		if c.ok && err != nil {
			t.Errorf("%s %s: %v", c.key, c.text, err)
		}
		if !c.ok && !errors.Is(err, ErrRefused) {
			t.Errorf("%s %s: err = %v, want refusal", c.key, c.text, err)
		}
	}
}

func TestLabelsNameStrategyAndMarket(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for _, s := range New().Specs() {
		if !strings.ContainsFunc(s.Label, func(r rune) bool { return unicode.Is(unicode.Han, r) }) || seen[s.Label] {
			t.Errorf("%s: label %q", s.Key, s.Label)
		}
		seen[s.Label] = true
		want := "美股·卖 put"
		if strings.Contains(s.Key, ".jp.") {
			want = "日股·卖 put"
		}
		if !strings.Contains(s.Label, want) {
			t.Errorf("%s: label %q lacks %q", s.Key, s.Label, want)
		}
	}
}

func TestEmptyMeansDefault(t *testing.T) {
	t.Parallel()
	p := New()
	for _, s := range p.Specs() {
		for _, in := range []string{"", "  "} {
			if got, err := p.Normalize(s.Key, in); err != nil || got != "" {
				t.Errorf("%s %q = %q, %v", s.Key, in, got, err)
			}
		}
	}
}

func TestNormalizeCanonicalAndKinds(t *testing.T) {
	t.Parallel()
	p := New()
	for _, c := range [][3]string{
		{"short_put.us.min_dte", "021", "21"}, {"short_put.us.max_spread", "0.10", "0.1"},
		{"short_put.jp.put_delta_max", "0.30", "0.3"}, {"short_put.us.min_dte", " 20 ", "20"},
	} {
		if got, err := p.Normalize(c[0], c[1]); err != nil || got != c[2] {
			t.Errorf("%v: %q, %v", c, got, err)
		}
	}
	for _, c := range [][2]string{
		{"short_put.us.min_dte", "1e1"}, {"short_put.us.min_dte", "20.0"}, {"short_put.us.min_dte", "-20"},
		{"short_put.us.max_spread", ".1"}, {"short_put.us.max_spread", "0.31"}, {"short_put.us.max_spread", "0.009"},
		{"short_put.jp.put_delta_max", "0.04"}, {"short_put.jp.put_delta_max", "0.51"},
	} {
		if _, err := p.Normalize(c[0], c[1]); !errors.Is(err, ErrRefused) {
			t.Errorf("%v: err = %v", c, err)
		}
	}
	if _, err := p.Normalize("nope", "1"); !errors.Is(err, ErrUnknownKey) {
		t.Errorf("unknown: %v", err)
	}
}

// covers: A2
func TestValidateCombinations(t *testing.T) {
	t.Parallel()
	p := New()
	cases := []struct {
		name    string
		in      map[string]string
		wantKey string
	}{
		{"defaults", nil, ""},
		{"us min above max", map[string]string{"short_put.us.min_dte": "40", "short_put.us.max_dte": "30"}, "short_put.us.min_dte"},
		{"us equal ok", map[string]string{"short_put.us.min_dte": "30", "short_put.us.max_dte": "30"}, ""},
		{"jp min above default max", map[string]string{"short_put.jp.min_dte": "70"}, "short_put.jp.min_dte"},
		{"jp narrow", map[string]string{"short_put.jp.min_dte": "30", "short_put.jp.max_dte": "64"}, "short_put.jp.max_dte"},
		{"jp exactly 35", map[string]string{"short_put.jp.min_dte": "30", "short_put.jp.max_dte": "65"}, ""},
		{"other scope not mixed", map[string]string{"short_put.us.min_dte": "40", "short_put.jp.max_dte": "65"}, ""},
	}
	for _, c := range cases {
		err := p.Validate(p.Resolve(c.in))
		if c.wantKey == "" {
			if err != nil {
				t.Errorf("%s: %v", c.name, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), c.wantKey) {
			t.Errorf("%s: err = %v, want key %s", c.name, err, c.wantKey)
		}
	}
}
