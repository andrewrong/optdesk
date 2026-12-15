package contracts_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func loadMacroPageV4(t *testing.T, name string) map[string]any {
	t.Helper()
	return readRaw(t, optionPageFixturesDir, "page.macro_page.v4."+name+".json")
}

func v4Views(m map[string]any) []any {
	return m["liquidity"].(map[string]any)["views"].([]any)
}

// TestPageSchemasV4 validates the fixtures of page.macro_page.v4: the liquidity block carries the three rows
// (level, drain, tightness); a row that is a gap has no state word.
func TestPageSchemasV4(t *testing.T) {
	t.Parallel()
	// covers: A4
	if _, err := os.Stat(filepath.Join(schemasDir, "page.macro_page.v4.json")); err != nil {
		t.Fatalf("schema page.macro_page.v4.json: %v", err)
	}
	s := compilePageV2(t, "page.macro_page.v4.json")
	for _, name := range []string{"golden", "gap"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if err := s.Validate(loadMacroPageV4(t, name)); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		})
	}
	t.Run("bad-version", func(t *testing.T) {
		t.Parallel()
		got := failuresOf(t, s.Validate(loadMacroPageV4(t, "bad-version")))
		if len(got) != 1 || got[0] != (leaf{"/schema_version", "const"}) {
			t.Errorf("failures = %v, want one /schema_version const", got)
		}
	})
	t.Run("two-views", func(t *testing.T) {
		t.Parallel()
		m := loadMacroPageV4(t, "golden")
		liq := m["liquidity"].(map[string]any)
		liq["views"] = v4Views(m)[:2]
		got := failuresOf(t, s.Validate(m))
		if !slices.Contains(got, leaf{"/liquidity/views", "minItems"}) {
			t.Errorf("failures = %v, want /liquidity/views minItems among them", got)
		}
	})
	t.Run("word-on-gap", func(t *testing.T) {
		t.Parallel()
		m := loadMacroPageV4(t, "gap")
		v := v4Views(m)[2].(map[string]any)
		v["state_word"] = "紧"
		if s.Validate(m) == nil {
			t.Error("a gap row with a state word validated")
		}
	})
}
