package market_state_page

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/compute/marketstateapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/vol"
)

// fakeVol answers VolPoints from a fixed table per FRED id.
type fakeVol struct{ points map[string][]vol.Point }

func (f fakeVol) VolPoints(_ context.Context, id string, from, to contracts.Day) ([]vol.Point, error) {
	var out []vol.Point
	for _, p := range f.points[id] {
		if p.Day >= from && p.Day <= to {
			out = append(out, p)
		}
	}
	return out, nil
}

// buildWithVol builds the page with v as the vol reader and returns the input the market function got and the page.
func buildWithVol(t *testing.T, v fakeVol) (marketstateapi.Input, map[string]any) {
	t.Helper()
	var got marketstateapi.Input
	c := fullConfig(t, sampleResult())
	c.Vol = v
	c.Market = func(in marketstateapi.Input) marketstateapi.Result {
		got = in
		return sampleResult()
	}
	b, err := Build(context.Background(), c, fakeSeries{}, testDay, time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	return got, decode(t, b)
}

func volTable() fakeVol {
	return fakeVol{points: map[string][]vol.Point{
		"VIXCLS": {{Day: "2026-11-12", Value: 18.5, Source: vol.SourceIBKR}, {Day: "2026-11-13", Value: 19.5, Source: vol.SourceIBKR}},
		"VXVCLS": {{Day: "2026-11-13", Value: 21.25, Source: vol.SourceFred}},
	}}
}

func TestMarketStateReadSeriesFallsBackToIbkr(t *testing.T) {
	t.Parallel()
	// covers: A3
	in, _ := buildWithVol(t, volTable())
	if len(in.VIXCLS) != 2 || in.VIXCLS[1].Value != 19.5 || in.VIXCLS[1].Day != "2026-11-13" {
		t.Fatalf("VIXCLS %v", in.VIXCLS)
	}
	if len(in.VXVCLS) != 1 || in.VXVCLS[0].Value != 21.25 {
		t.Fatalf("VXVCLS %v", in.VXVCLS)
	}
}

func TestMarketStateReportsVolSource(t *testing.T) {
	t.Parallel()
	// covers: A4
	_, page := buildWithVol(t, volTable())
	var notes []string
	for _, n := range page["notes"].([]any) {
		notes = append(notes, n.(string))
	}
	want := "VIX " + labelIBKR + "，VIX3M " + labelFred
	if !strings.Contains(strings.Join(notes, "|"), want) {
		t.Fatalf("notes %q lack %q", notes, want)
	}
}

func TestMarketStateUsesPreferredVolSourceKeepsSubject(t *testing.T) {
	t.Parallel()
	// covers: A5
	// The reader returns the preferred (fred) value of a day both sources have; the stored figures stay joined by
	// the FRED id, which fakeReadings checks as the subject of its readings.
	in, page := buildWithVol(t, fakeVol{points: map[string][]vol.Point{
		"VIXCLS": {{Day: "2026-11-13", Value: 17.2, Source: vol.SourceFred}},
		"VXVCLS": {{Day: "2026-11-13", Value: 19.9, Source: vol.SourceFred}},
	}})
	if len(in.VIXCLS) != 1 || in.VIXCLS[0].Value != 17.2 {
		t.Fatalf("VIXCLS %v", in.VIXCLS)
	}
	rows := page["market"].(map[string]any)["rows"].([]any)
	found := false
	for _, r := range rows {
		if r.(map[string]any)["id"] == "vix" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no vix row in %v", rows)
	}
}
