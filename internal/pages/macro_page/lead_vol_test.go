package macro_page

import (
	"context"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/vol"
)

// fakeVol answers VolPoints from a fixed table per FRED id, filtered by the day range.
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

func volLeadText(t *testing.T, v fakeVol) string {
	t.Helper()
	c := leadCfg(healthy())
	c.Vol = v
	rows := leadRows(t, buildWith(t, leadSeries(t), c))
	return rows[3]["text"].(string)
}

func TestMacroLeadIndexIVFallsBackToIbkr(t *testing.T) {
	t.Parallel()
	// covers: A1
	got := volLeadText(t, fakeVol{points: map[string][]vol.Point{
		"VIXCLS": {{Day: "2026-11-04", Value: 17.2, Source: vol.SourceFred}},
		"VXNCLS": {{Day: "2026-11-04", Value: 22.5, Source: vol.SourceIBKR}},
		"RVXCLS": {{Day: "2026-11-04", Value: 20.1, Source: vol.SourceFred}},
	}})
	if !strings.Contains(got, "VXN 22.50") || strings.Contains(got, "VXN 21.00") {
		t.Fatalf("text %q", got)
	}
}

func TestMacroLeadReportsVolSource(t *testing.T) {
	t.Parallel()
	// covers: A2
	got := volLeadText(t, fakeVol{points: map[string][]vol.Point{
		"VIXCLS": {{Day: "2026-11-04", Value: 17.2, Source: vol.SourceFred}},
		"VXNCLS": {{Day: "2026-11-04", Value: 22.5, Source: vol.SourceIBKR}},
		"RVXCLS": {{Day: "2026-11-04", Value: 20.1, Source: vol.SourceIBKR}},
	}})
	want := "VIX 17.20 [" + labelFred + "] · VXN 22.50 [" + labelIBKR + "] · RVX 20.10 [" + labelIBKR + "]"
	if got != want {
		t.Fatalf("text %q want %q", got, want)
	}
}
