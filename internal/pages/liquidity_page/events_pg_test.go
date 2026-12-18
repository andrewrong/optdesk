//go:build pg

package liquidity_page

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
	"github.com/andrewrong/optdesk/internal/store/series"
)

func decodeBuild(t *testing.T, in Input) pageDoc {
	t.Helper()
	b, err := Build(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	var d pageDoc
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	return d
}

// covers: A6
func TestLiquidityPageEventsFromStoredSeries(t *testing.T) {
	ctx := context.Background()
	roles := []string{"ot_owner", "ot_runner", "ot_w_series_fred", "ot_ro_pages"}
	name := pgtest.NewDatabase(t, roles, "0002_series.sql", "0014_series_unit_index_points.sql")
	w, err := series.Open(ctx, pgtest.ConnURL(t, name, "ot_w_series_fred"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	// The stored history is the fixture history since 2000, written through the real store.
	for _, pts := range fixtureReader() {
		for i := range pts {
			pts[i].RealtimeEnd = pts[i].RealtimeStart
			pts[i].Source, pts[i].SourceRevision = "fred", "r1"
			if pts[i].Unit == "ccy_amount" {
				pts[i].Currency = "USD"
			}
		}
		if err := w.InsertSeriesPoints(ctx, pts); err != nil {
			t.Fatal(err)
		}
	}
	r, err := series.Open(ctx, pgtest.ConnURL(t, name, "ot_ro_pages"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })

	in := fixtureInput()
	in.Reader = r
	d := decodeBuild(t, in)
	for _, c := range []string{"d1", "d2"} {
		ch := d.chart(t, "q4", c, "all")
		for _, day := range []string{"2008-09-15", "2019-09-17", "2020-03-16"} {
			i := slices.IndexFunc(ch.Markers, func(m markerDoc) bool { return m.Kind == "event" && m.Day == day })
			if i < 0 {
				t.Fatalf("%s has no event marker on %s", c, day)
			}
			var stored bool
			for _, id := range []string{"BAA10Y", "VIXCLS"} {
				pts, err := r.SeriesPoints(ctx, id, contracts.Day(day), contracts.Day(day))
				if err != nil {
					t.Fatal(err)
				}
				stored = stored || len(pts) == 1
			}
			if !stored {
				t.Fatalf("event %s has no stored point", day)
			}
		}
	}
}
