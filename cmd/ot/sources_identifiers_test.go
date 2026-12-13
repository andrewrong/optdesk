package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

// covers: A5
func TestSourcesShowListsIdentifiers(t *testing.T) {
	t.Parallel()
	a, _ := testApp(t, "OT_PG_DSN_PAGES=pages-dsn\n")
	a.deps.listSourceIdentifiers = func(context.Context, string) ([]sourceIdentifier, error) {
		return []sourceIdentifier{
			{Type: "stock", Name: "AAPL", Scheme: "ibkr_conid", Value: "265598"},
			{Type: "stock", Name: "AAPL", Scheme: "sym_yfinance", Value: "AAPL"},
			{Type: "fx", Name: "USD.JPY", Scheme: "sym_fred", Value: "DEXJPUS"},
		}, nil
	}
	var out bytes.Buffer
	a.stdout = &out
	if err := commands["sources"](a, []string{"show"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"stock/AAPL ibkr_conid = 265598", "stock/AAPL sym_yfinance = AAPL", "fx/USD.JPY sym_fred = DEXJPUS"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
}
