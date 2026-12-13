package sourceorder

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// covers: A1
func TestDefaultHoldsTodaysOrder(t *testing.T) {
	t.Parallel()
	c := Default()
	cases := []struct {
		name string
		got  []string
		want []string
	}{
		{"us stock", c.Fetch("price_bar", "us_stock"), []string{"yfinance"}},
		{"jp stock", c.Fetch("price_bar", "jp_stock"), []string{"yfinance"}},
		{"index", c.Fetch("price_bar", "index"), []string{"ibkr"}},
		{"other class", c.Fetch("price_bar", "other"), []string{"ibkr"}},
		{"fx", c.Fetch("fx_rate", ""), []string{"ibkr_midpoint", "fred_h10"}},
		{"series", c.Series("BAA10Y"), []string{"fred"}},
		{"series with nyfed", c.Series("SOFR"), []string{"fred", "nyfed"}},
		{"price_bar rank", c.Rank("price_bar"), []string{"ibkr", "yfinance"}},
		{"fx_rate rank", c.Rank("fx_rate"), []string{"ibkr_midpoint", "fred_h10"}},
	}
	for _, tc := range cases {
		if !reflect.DeepEqual(tc.got, tc.want) {
			t.Errorf("%s = %v, want %v", tc.name, tc.got, tc.want)
		}
	}
	if c.Origin() != "default" {
		t.Errorf("origin = %q, want default", c.Origin())
	}
	if c.Rank("vix_series") != nil {
		t.Errorf("vix_series rank is still configured")
	}
}

// covers: A2
func TestParseChangesOrder(t *testing.T) {
	t.Parallel()
	c, err := Parse([]byte("[fx_rate]\ndefault = [\"fred_h10\", \"ibkr_midpoint\"]\n"+
		"[price_bar]\nindex = [\"yfinance\", \"ibkr\"]\n[series_point.series]\nBAA10Y = [\"nyfed\"]\n"), "test")
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Fetch("fx_rate", "x"); !reflect.DeepEqual(got, []string{"fred_h10", "ibkr_midpoint"}) {
		t.Errorf("fx = %v", got)
	}
	if got := c.Fetch("price_bar", "index"); !reflect.DeepEqual(got, []string{"yfinance", "ibkr"}) {
		t.Errorf("index = %v", got)
	}
	if got := c.Series("BAA10Y"); !reflect.DeepEqual(got, []string{"nyfed"}) {
		t.Errorf("series = %v", got)
	}
	if got := c.Fetch("price_bar", "us_stock"); !reflect.DeepEqual(got, []string{"yfinance"}) {
		t.Errorf("an entry the file leaves out keeps the default, got %v", got)
	}
	if c.Origin() != "test" {
		t.Errorf("origin = %q", c.Origin())
	}
}

// covers: A4
func TestParseRefusesInvalid(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"not toml":         "[price_bar\n",
		"repeated source":  "[fx_rate]\ndefault = [\"fred_h10\", \"fred_h10\"]\n",
		"empty source":     "[fx_rate]\ndefault = [\"\"]\n",
		"empty list":       "[price_bar]\nindex = []\n",
		"unknown dataset":  "[vix_series]\ndefault = [\"fred\"]\n",
		"unknown key":      "[price_bar]\nindexx = [\"ibkr\"]\n",
		"fetch not ranked": "[price_bar]\nindex = [\"stooq\"]\n",
	}
	for name, raw := range cases {
		if _, err := Parse([]byte(raw), "f"); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// covers: A4
func TestLoadMissingFileIsDefault(t *testing.T) {
	t.Parallel()
	c, err := Load(filepath.Join(t.TempDir(), "sources.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Origin() != "default" || !reflect.DeepEqual(c.Fetch("price_bar", "index"), []string{"ibkr"}) {
		t.Errorf("missing file did not give the default: origin %q", c.Origin())
	}
}

// covers: A4
func TestLoadInvalidFileNamesPathAndReason(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "sources.toml")
	if err := os.WriteFile(p, []byte("[fx_rate]\ndefault = [\"a\", \"a\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Load(p)
	if err == nil || !strings.Contains(err.Error(), p) || !strings.Contains(err.Error(), "repeated") {
		t.Fatalf("error = %v, want the path and the reason", err)
	}
}

// covers: A5
func TestLinesListEveryEntry(t *testing.T) {
	t.Parallel()
	lines := strings.Join(Default().Lines(), "\n")
	for _, want := range []string{
		"price_bar/us_stock = yfinance", "price_bar/index = ibkr", "fx_rate = ibkr_midpoint, fred_h10",
		"series_point = fred", "series_point/SOFR = fred, nyfed", "rank price_bar = ibkr, yfinance",
	} {
		if !strings.Contains(lines, want) {
			t.Errorf("lines lack %q:\n%s", want, lines)
		}
	}
}
