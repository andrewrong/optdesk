package fredseries

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/sourceorder"
)

func runWithOrder(t *testing.T, toml, registrySecond string) (*fakeSource, *registryWriter) {
	t.Helper()
	c, err := sourceorder.Parse([]byte(toml), "test")
	if err != nil {
		t.Fatal(err)
	}
	w := &registryWriter{defs: defOf("SOFR", registrySecond)}
	second := &fakeSource{results: []fetchResult{{points: []contracts.SeriesPoint{sofr(4.3)}}}}
	j, err := NewWithSecondary(&fakeSource{}, second, w, fakeClock{})
	if err != nil {
		t.Fatal(err)
	}
	if !WithSourceOrder(j, c) {
		t.Fatal("order refused")
	}
	k := []contracts.ExpectedKey{{DatasetID: "obs.series_point", SubjectKey: "SOFR"}}
	j.Run(context.Background(), "2026-11-05", k)
	return second, w
}

// covers: A2
func TestFetchOrderFollowsSourceConfig(t *testing.T) {
	t.Parallel()
	t.Run("the config names nyfed, the registry column does not", func(t *testing.T) {
		t.Parallel()
		second, w := runWithOrder(t, "[series_point.series]\nSOFR = [\"fred\", \"nyfed\"]\n", "")
		if len(second.plans) != 1 || len(w.fills) != 1 {
			t.Fatalf("plans %v fills %v", second.plans, w.fills)
		}
	})
	t.Run("the registry column names nyfed, the config does not", func(t *testing.T) {
		t.Parallel()
		second, w := runWithOrder(t, "[series_point.series]\nSOFR = [\"fred\"]\n", "nyfed")
		if len(second.plans) != 0 || len(w.fills) != 0 {
			t.Fatalf("plans %v fills %v", second.plans, w.fills)
		}
	})
}
