package home_market

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/vol"
)

// fakeVolReader answers VolPoints from a fixed table per FRED id.
type fakeVolReader map[string][]vol.Point

func (f fakeVolReader) VolPoints(_ context.Context, id string, from, to contracts.Day) ([]vol.Point, error) {
	var out []vol.Point
	for _, p := range f[id] {
		if p.Day >= from && p.Day <= to {
			out = append(out, p)
		}
	}
	return out, nil
}

func volConfig(v vol.Reader) Config {
	c := config(nil)
	c.Vol = v
	return c
}

func volLevel(t *testing.T, b []byte, name string) (text, source string) {
	t.Helper()
	var d struct {
		Card struct {
			VolIndices []struct {
				Name  string `json:"name"`
				Level struct {
					Text string `json:"text"`
				} `json:"level"`
				SourceText string `json:"source_text"`
			} `json:"vol_indices"`
		} `json:"card"`
	}
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	for _, v := range d.Card.VolIndices {
		if v.Name == name {
			return v.Level.Text, v.SourceText
		}
	}
	t.Fatalf("no vol index %s", name)
	return "", ""
}

// covers: A1
func TestMarketCardFallsBackToIbkrIndex(t *testing.T) {
	s := fullSeries()
	s["VIXCLS"] = nil // FRED has no value
	v := fakeVolReader{"VIXCLS": {{Day: "2026-11-06", Value: 19.5, Source: vol.SourceIBKR}}}
	b := build(t, volConfig(v), s)
	text, _ := volLevel(t, b, "VIX")
	if text != "19.50" {
		t.Fatalf("VIX level = %q, want 19.50 from IBKR", text)
	}
}

// covers: A2
func TestMarketCardUsesPreferredVolSource(t *testing.T) {
	v := fakeVolReader{"VIXCLS": {{Day: "2026-11-06", Value: 18.2, Source: vol.SourceFred}}}
	b := build(t, volConfig(v), fullSeries())
	text, _ := volLevel(t, b, "VIX")
	if text != "18.20" {
		t.Fatalf("VIX level = %q, want 18.20 from the preferred source", text)
	}
	v = fakeVolReader{"VIXCLS": {{Day: "2026-11-06", Value: 17.456, Source: vol.SourceIBKR}}}
	text, _ = volLevel(t, build(t, volConfig(v), fullSeries()), "VIX")
	if text != "17.46" {
		t.Fatalf("VIX level = %q, want 17.46 (the preferred source, two decimals)", text)
	}
}

// covers: A3
func TestMarketCardReportsVolSource(t *testing.T) {
	v := fakeVolReader{
		"VIXCLS": {{Day: "2026-11-06", Value: 18.2, Source: vol.SourceFred}},
		"VXNCLS": {{Day: "2026-11-06", Value: 21, Source: vol.SourceIBKR}},
	}
	b := build(t, volConfig(v), fullSeries())
	_, vix := volLevel(t, b, "VIX")
	_, vxn := volLevel(t, b, "VXN")
	if vix != "来源：FRED VIXCLS" || vxn != "来源：IBKR 指数日线" {
		t.Fatalf("sources = %q, %q", vix, vxn)
	}
}
