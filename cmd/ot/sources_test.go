package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// covers: A1
func TestDefaultSourceOrderMatchesToday(t *testing.T) {
	t.Parallel()
	a, _ := testApp(t, "")
	c, err := a.loadSourceOrder()
	if err != nil {
		t.Fatal(err)
	}
	// the routes and priorities the code spelled before the order moved into the file
	for name, tc := range map[string]struct{ got, want []string }{
		"us stock bars":    {c.Fetch("price_bar", "us_stock"), []string{"yfinance"}},
		"jp stock bars":    {c.Fetch("price_bar", "jp_stock"), []string{"yfinance"}},
		"index bars":       {c.Fetch("price_bar", "index"), []string{"ibkr"}},
		"fx":               {c.Fetch("fx_rate", "default"), []string{"ibkr_midpoint", "fred_h10"}},
		"fred series":      {c.Series("BAA10Y"), []string{"fred"}},
		"nyfed series":     {c.Series("SOFR"), []string{"fred", "nyfed"}},
		"price_bar rank":   {c.Rank("price_bar"), []string{"ibkr", "yfinance"}},
		"fx_rate rank":     {c.Rank("fx_rate"), []string{"ibkr_midpoint", "fred_h10"}},
		"fred router rank": {routerRank(c, "fred"), []string{"fred"}},
	} {
		if !reflect.DeepEqual(tc.got, tc.want) {
			t.Errorf("%s = %v, want %v", name, tc.got, tc.want)
		}
	}
	if c.Rank("vix_series") != nil {
		t.Error("vix_series is still configured")
	}
}

// pointAt makes the app read the source order from path.
func pointAt(a *app, path string) {
	orig := a.getenv
	a.getenv = func(k string) string {
		if k == "OT_SOURCES_FILE" {
			return path
		}
		return orig(k)
	}
}

func writeOrderFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// covers: A4
func TestSourceConfigFileAtStart(t *testing.T) {
	t.Parallel()
	t.Run("an invalid file refuses the start and says why", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, fullEnv)
		writeOrderFile(t, filepath.Join(r.a.getenv("OT_HOME"), "sources.toml"), "[fx_rate]\ndefault = [\"fred_h10\", \"fred_h10\"]\n")
		err := runWired(r.a, []string{"--day", "2026-11-04"})
		if !errors.Is(err, errSourceOrder) || !strings.Contains(err.Error(), "repeated") {
			t.Fatalf("an invalid source order gave %v", err)
		}
	})
	t.Run("the file named by OT_SOURCES_FILE is the one read", func(t *testing.T) {
		t.Parallel()
		a, _ := testApp(t, "")
		p := filepath.Join(t.TempDir(), "other.toml")
		writeOrderFile(t, p, "[fx_rate\n")
		pointAt(a, p)
		if _, err := a.loadSourceOrder(); !errors.Is(err, errSourceOrder) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("a missing file is the default order", func(t *testing.T) {
		t.Parallel()
		a, _ := testApp(t, "")
		c, err := a.loadSourceOrder()
		if err != nil || c.Origin() != "default" {
			t.Fatalf("origin %q, error %v", c.Origin(), err)
		}
	})
	t.Run("a valid file changes the order", func(t *testing.T) {
		t.Parallel()
		a, _ := testApp(t, "")
		writeOrderFile(t, filepath.Join(a.getenv("OT_HOME"), "sources.toml"), "[price_bar]\nus_stock = [\"ibkr\"]\n")
		c, err := a.loadSourceOrder()
		if err != nil || !reflect.DeepEqual(c.Fetch("price_bar", "us_stock"), []string{"ibkr"}) {
			t.Fatalf("order %v, error %v", c.Fetch("price_bar", "us_stock"), err)
		}
	})
}

// covers: A5
func TestSourcesShowListsOrder(t *testing.T) {
	t.Parallel()
	show := func(t *testing.T, a *app) string {
		t.Helper()
		var out bytes.Buffer
		a.stdout = &out
		if err := commands["sources"](a, []string{"show"}); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	t.Run("the default order says it is the default", func(t *testing.T) {
		t.Parallel()
		a, _ := testApp(t, "")
		got := show(t, a)
		for _, want := range []string{"default", "price_bar/us_stock = yfinance", "price_bar/index = ibkr", "fx_rate = ibkr_midpoint, fred_h10",
			"series_point/SOFR = fred, nyfed", "rank price_bar = ibkr, yfinance"} {
			if !strings.Contains(got, want) {
				t.Errorf("output lacks %q:\n%s", want, got)
			}
		}
	})
	t.Run("a file shows its path and its order", func(t *testing.T) {
		t.Parallel()
		a, _ := testApp(t, "")
		p := filepath.Join(a.getenv("OT_HOME"), "sources.toml")
		writeOrderFile(t, p, "[price_bar]\nus_stock = [\"ibkr\", \"yfinance\"]\n")
		got := show(t, a)
		if !strings.Contains(got, p) || !strings.Contains(got, "price_bar/us_stock = ibkr, yfinance") {
			t.Errorf("output:\n%s", got)
		}
	})
	t.Run("an invalid file is an error", func(t *testing.T) {
		t.Parallel()
		a, _ := testApp(t, "")
		writeOrderFile(t, filepath.Join(a.getenv("OT_HOME"), "sources.toml"), "x = 1\n")
		if err := commands["sources"](a, []string{"show"}); !errors.Is(err, errSourceOrder) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("another subcommand is refused", func(t *testing.T) {
		t.Parallel()
		a, _ := testApp(t, "")
		if err := commands["sources"](a, []string{"edit"}); err == nil {
			t.Fatal("accepted")
		}
	})
}
