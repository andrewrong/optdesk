package main

import "testing"

func TestHouseholdWireMargin(t *testing.T) {
	t.Parallel()
	// covers: A4
	a, _ := testApp(t, "")
	a.profile.Name = "real"
	a.deps = newDeps()
	writeBookText(t, a, bookText("m", "b", "m", "c"))
	prev := a.getenv
	a.getenv = func(k string) string {
		if k == marginSourcesEnv {
			return "b=estimate"
		}
		return prev(k)
	}
	cfg := householdConfig(a, siteReaders{})
	want := map[string]string{"m": "real", "b": "estimate", "c": "cash"}
	if len(cfg.MarginSources) != len(want) {
		t.Fatalf("MarginSources = %v, want %v", cfg.MarginSources, want)
	}
	for k, v := range want {
		if cfg.MarginSources[k] != v {
			t.Errorf("source of %s = %q, want %q", k, cfg.MarginSources[k], v)
		}
	}
	if cfg.Margin == nil {
		t.Error("no Margin hook passed")
	}
}
