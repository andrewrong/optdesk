package instrumentclass

import (
	"strings"
	"testing"
)

// covers: A1
func TestClassifyFxNeverTokyoStock(t *testing.T) {
	t.Parallel()
	c, err := Classify(Input{Kind: "fx", Currency: "JPY", Exchange: "IDEALPRO", Symbol: "USD.JPY"})
	if err != nil {
		t.Fatalf("fx USD.JPY: %v", err)
	}
	if c.Kind != KindFX || c.Market != MarketFX || c.SecType != "CASH" {
		t.Fatalf("class = %+v, want kind fx, market FX, secType CASH", c)
	}
	if strings.HasSuffix(c.YahooSymbol, ".T") {
		t.Fatalf("fx got a Tokyo suffix: %q", c.YahooSymbol)
	}
	if err := ValidateSymbol(Input{Kind: "fx", Currency: "JPY", Symbol: "USD.JPY"}); err != nil {
		t.Fatalf("dot symbol of an fx pair rejected: %v", err)
	}
}

// covers: A2
func TestClassifyTokyoStock(t *testing.T) {
	t.Parallel()
	c, err := Classify(Input{Kind: "stock", Currency: "JPY", Exchange: "TSEJ", Symbol: "7203"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Market != MarketJP || c.Calendar != "XTKS" || c.SecType != "STK" || c.YahooSymbol != "7203.T" {
		t.Fatalf("class = %+v", c)
	}
	if err := ValidateSymbol(Input{Kind: "stock", Currency: "JPY", Exchange: "TSEJ", Symbol: "7203.T"}); err == nil {
		t.Fatal("dotted Tokyo symbol accepted")
	}
	if err := ValidateSymbol(Input{Kind: "etf", Currency: "JPY", Symbol: "1306.T"}); err == nil {
		t.Fatal("dotted Tokyo etf symbol accepted")
	}
}

func TestClassifyUsStock(t *testing.T) {
	t.Parallel()
	c, err := Classify(Input{Kind: "stock", Currency: "USD", Symbol: "BRK.B"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Market != MarketUS || c.Calendar != "XNYS" || c.YahooSymbol != "BRK.B" || c.Exchange != "SMART" {
		t.Fatalf("class = %+v", c)
	}
}

// covers: A3
func TestClassifyUnknownKindErrors(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"", "bond", "STOCKS"} {
		c, err := Classify(Input{Kind: kind, Currency: "JPY", Exchange: "TSEJ", Symbol: "7203"})
		if err == nil {
			t.Fatalf("kind %q: no error, class %+v", kind, c)
		}
		if err := ValidateSymbol(Input{Kind: kind, Currency: "JPY", Symbol: "7203"}); err == nil {
			t.Fatalf("kind %q: ValidateSymbol accepted", kind)
		}
	}
}

func TestSecTypeConversion(t *testing.T) {
	t.Parallel()
	for sec, kind := range map[string]Kind{"STK": KindStock, "IND": KindIndex, "OPT": KindOption, "CASH": KindFX} {
		got, err := KindOfSecType(sec)
		if err != nil || got != kind {
			t.Fatalf("KindOfSecType(%q) = %q, %v", sec, got, err)
		}
		if back, err := SecTypeOfKind(string(kind)); err != nil || back != sec {
			t.Fatalf("SecTypeOfKind(%q) = %q, %v", kind, back, err)
		}
	}
	if _, err := KindOfSecType(""); err == nil {
		t.Fatal("empty secType accepted")
	}
	if s, err := SecTypeOfKind("etf"); err != nil || s != "STK" {
		t.Fatalf("etf secType = %q, %v", s, err)
	}
}

func TestCurrencyOfMarket(t *testing.T) {
	t.Parallel()
	for m, want := range map[Market]string{MarketUS: "USD", MarketJP: "JPY", MarketEU: "EUR"} {
		if got, ok := CurrencyOfMarket(m); !ok || got != want {
			t.Fatalf("CurrencyOfMarket(%s) = %q, %v; want %q", m, got, ok, want)
		}
	}
	if _, ok := CurrencyOfMarket(MarketFX); ok {
		t.Fatal("FX has no currency")
	}
}

func TestLocalSymbol(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		in   Input
		ext  string
		want string
	}{
		{"tokyo stock", Input{Kind: "stock", Currency: "JPY"}, "7974.T", "7974"},
		{"tokyo option underlying", Input{Kind: "OPT", Currency: "JPY"}, "7974.T", "7974"},
		{"us keeps suffix", Input{Kind: "stock", Currency: "USD"}, "ABC.T", "ABC.T"},
		{"only suffix left", Input{Kind: "stock", Currency: "JPY"}, ".T", ".T"},
		{"unplaced", Input{Kind: "stock"}, "7974.T", "7974.T"},
	}
	for _, c := range cases {
		if got := LocalSymbol(c.in, c.ext); got != c.want {
			t.Errorf("%s: LocalSymbol = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestCutVendorSuffix(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{"7203.T": "7203", "0700.HK": "0700", "AAPL": "AAPL"} {
		got, ok := CutVendorSuffix(in)
		if got != want || ok != (in != want) {
			t.Errorf("CutVendorSuffix(%q) = %q, %v", in, got, ok)
		}
	}
}
