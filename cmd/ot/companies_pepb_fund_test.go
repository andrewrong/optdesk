package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/atombender/go-jsonschema/pkg/types"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/underlying"
)

func TestCompaniesPepbWiredWithFundFlag(t *testing.T) {
	// covers: A5
	t.Parallel()
	a := companiesApp(t)
	a.deps.ext = map[string]any{extFundamentals: fundamentalsDeps{fn: fixtureFuncs()}}
	day := types.SerializableDate{Time: companiesClock.Now().AddDate(0, 0, -1)}
	last := 50.0
	row := func(sym, issuer, kind string) underlying.Row {
		return underlying.Row{Key: "US:" + sym, Symbol: sym, Market: "US", Issuer: issuer, Kind: kind, Status: underlying.StatusActive}
	}
	rd := siteReaders{
		view: fxFakeView{},
		underlying: &fakeListReader{rows: []underlying.Row{
			row("FND", "cik:0000000001", underlying.KindETF), row("COM", "cik:0000000002", underlying.KindStock),
		}},
		catalog: fxFakeCatalog{1, 2},
		names:   fxFakeNames{{InstrumentID: 1, Type: "etf", Name: "FND"}, {InstrumentID: 2, Type: "stock", Name: "COM"}},
		bars: fxFakeBars{quotes: []contracts.QuoteSnapshot{
			{InstrumentID: 1, SessionDay: day, Last: &last}, {InstrumentID: 2, SessionDay: day, Last: &last},
		}},
		ext: map[string]any{siteFactsKey: store.FactReader(fxFakeFacts{})},
	}
	body, err := buildCompanies(context.Background(), a, companiesClock, "2026-11-06", rd)
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		Pepb struct {
			Rows []struct {
				Symbol string
				PE, PB struct{ Text string }
			}
		}
	}
	if err := json.Unmarshal(body, &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Pepb.Rows) != 2 {
		t.Fatalf("pepb rows: %s", body)
	}
	for _, r := range page.Pepb.Rows {
		fund := r.Symbol == "FND"
		for _, text := range []string{r.PE.Text, r.PB.Text} {
			if got := strings.Contains(text, "not_a_company"); got != fund {
				t.Errorf("%s: %q, not_a_company = %v, want %v", r.Symbol, text, got, fund)
			}
		}
	}
}
