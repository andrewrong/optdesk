package contracts_test

import (
	"maps"
	"testing"
)

// pageV1Minimal builds the smallest instance of a page.<name>.v1.json whose strings follow the
// Id pattern; extra maps further patterns to a value.
func pageV1Minimal(t *testing.T, name string, extra map[string]string) map[string]any {
	t.Helper()
	overrides := map[string]string{"^[A-Za-z0-9_-]{1,64}$": "id_1"}
	maps.Copy(overrides, extra)
	raw := readRaw(t, schemasDir, name)
	inst, ok := minimal(t, schemasDir, name, raw, overrides).(map[string]any)
	if !ok {
		t.Fatalf("%s is not an object schema", name)
	}
	return inst
}

func pageV1Gap() map[string]any {
	return map[string]any{"kind": "gap", "reason": "no_data", "text": "no data yet"}
}

// pageV1Valid reports whether the instance validates against the page schema.
func pageV1Valid(t *testing.T, name string, m map[string]any) bool {
	t.Helper()
	return compilePageV2(t, name).Validate(pageV2JSON(t, m)) == nil
}
