//go:build pg

package findingpg

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/store/finding"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
)

// covers: A8
func TestFindingpgVolDivergenceProbe(t *testing.T) {
	t.Parallel()
	name := pgtest.VolDatabase(t)
	// VIX: 12-01 equal, 12-02 differs by 1% (diverged), 12-03 differs by 0.25% (not), 12-04 only FRED has a value.
	for day, v := range map[string][2]float64{"2026-12-01": {20, 20}, "2026-12-02": {20, 20.2}, "2026-12-03": {20, 20.05}} {
		pgtest.VolSeriesPoint(t, name, "VIXCLS", day, v[0])
		pgtest.VolBar(t, name, 1, day, v[1])
	}
	pgtest.VolSeriesPoint(t, name, "VIXCLS", "2026-12-04", 21)
	// VXN: 12-02 differs by 2% (diverged).
	pgtest.VolSeriesPoint(t, name, "VXNCLS", "2026-12-02", 100)
	pgtest.VolBar(t, name, 2, "2026-12-02", 102)

	ctx := context.Background()
	p, err := OpenProbe(ctx, pgtest.ConnURL(t, name, "ot_w_datacheck"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	got, err := p.VolDivergences(ctx, "2026-12-01", "2026-12-04")
	if err != nil {
		t.Fatal(err)
	}
	want := []finding.VolDivergence{
		{Metric: "VIX", Day: "2026-12-02", BasisPoints: 100},
		{Metric: "VXN", Day: "2026-12-02", BasisPoints: 200},
	}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("divergences = %+v, want %+v", got, want)
	}
}
