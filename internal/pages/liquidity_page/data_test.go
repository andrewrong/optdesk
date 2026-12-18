package liquidity_page

import (
	"context"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/atombender/go-jsonschema/pkg/types"
)

// fakeReader answers the stored points of a series id, whatever the range.
type fakeReader map[string][]contracts.SeriesPoint

func (f fakeReader) SeriesPoints(_ context.Context, id string, _, _ contracts.Day) ([]contracts.SeriesPoint, error) {
	return f[id], nil
}

func date(s string) types.SerializableDate {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return types.SerializableDate{Time: t}
}

func pt(id, obs, rt string, v float64, unit contracts.SeriesUnit, status string) contracts.SeriesPoint {
	val := v
	p := contracts.SeriesPoint{SeriesID: id, ObservationDate: date(obs), RealtimeStart: date(rt), Unit: unit, Status: status, Value: &val}
	p.PublishedAt = date(rt).Time
	return p
}

// covers: A2
func TestLatestVintageAndUnits(t *testing.T) {
	t.Parallel()
	const ccy, pct contracts.SeriesUnit = "ccy_amount", "percent"
	r := fakeReader{
		"WRBWFRBL": {
			pt("WRBWFRBL", "2026-12-09", "2026-12-10", 3042910000000, ccy, "present"),
			pt("WRBWFRBL", "2026-12-09", "2026-12-12", 3000000000000, ccy, "present"), // later vintage wins
			pt("WRBWFRBL", "2026-12-16", "2026-12-17", 2919473000000, ccy, "present"),
			pt("WRBWFRBL", "2026-12-16", "2026-12-18", 1, ccy, "no_value"), // not present: never used
		},
		"SOFR": {pt("SOFR", "2026-12-16", "2026-12-17", 4.18, pct, "present")},
	}
	got, err := loadSeries(context.Background(), r, "WRBWFRBL", "2026-12-01", "2026-12-18")
	if err != nil {
		t.Fatal(err)
	}
	want := compute.Series{{Day: "2026-12-09", Value: 30000}, {Day: "2026-12-16", Value: 29194.73}}
	if len(got) != len(want) {
		t.Fatalf("points = %v, want %v", got, want)
	}
	for i := range want {
		if got[i].Day != want[i].Day || diff(got[i].Value, want[i].Value) > 1e-9 {
			t.Fatalf("point %d = %v, want %v", i, got[i], want[i])
		}
	}
	rate, err := loadSeries(context.Background(), r, "SOFR", "2026-12-01", "2026-12-18")
	if err != nil || len(rate) != 1 || rate[0].Value != 4.18 {
		t.Fatalf("percent series = %v, %v; want 4.18 unchanged", rate, err)
	}
}

func diff(a, b float64) float64 {
	if a > b {
		return a - b
	}
	return b - a
}
