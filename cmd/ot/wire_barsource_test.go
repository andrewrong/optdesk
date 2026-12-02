package main

import (
	"context"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/sources"
)

type fakeBarSource struct{}

func (fakeBarSource) DailyBars(context.Context, sources.BarRequest) (sources.BarResult, error) {
	return sources.BarResult{}, nil
}

func TestRegistryHasYfinance(t *testing.T) {
	t.Parallel()
	if _, ok := barSources["yfinance"]; !ok || len(barSources) != 1 {
		t.Fatalf("registry %v", barSources)
	}
	src, err := jobFactory{}.barSource("yfinance")
	if err != nil || src == nil {
		t.Fatalf("yfinance: %v %v", src, err)
	}
}

func TestUnknownSourceIdIsError(t *testing.T) {
	t.Parallel()
	_, err := jobFactory{}.barSource("tiingo")
	if err == nil || !strings.Contains(err.Error(), `"tiingo"`) || !strings.Contains(err.Error(), "yfinance") {
		t.Fatalf("error %v", err)
	}
}

func TestSwitchIsRegistryEntry(t *testing.T) {
	t.Parallel()
	var got string
	reg := map[string]barSourceFunc{
		"yfinance": barSources["yfinance"],
		"tiingo": func(socket string) (sources.BarSource, error) {
			got = socket
			return fakeBarSource{}, nil
		},
	}
	src, err := jobFactory{calendarSocket: "/run/pyside.sock"}.barSourceIn(reg, "tiingo")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := src.(fakeBarSource); !ok {
		t.Fatalf("source %T", src)
	}
	if got != "/run/pyside.sock" {
		t.Fatalf("socket %q", got)
	}
}
