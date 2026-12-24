package fredseries

import (
	"context"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/sources"
	"github.com/andrewrong/optdesk/internal/store/observationmem"
	"github.com/andrewrong/optdesk/internal/store/seriesdef"
)

// revisedSource has one value per asked series and day, the current one of the publisher.
type revisedSource struct{ value float64 }

func (s *revisedSource) Fetch(_ context.Context, p sources.FetchPlan) ([]contracts.SeriesPoint, error) {
	from, _ := time.Parse(dayLayout, string(p.From))
	to, _ := time.Parse(dayLayout, string(p.To))
	var out []contracts.SeriesPoint
	for _, id := range p.SeriesIDs {
		for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
			pt := valOn(s.value, d.Format(dayLayout))
			pt.SeriesID = id
			out = append(out, pt)
		}
	}
	return out, nil
}

// revisedWriter keeps the newest value of each series and day.
type revisedWriter map[string]float64

func (revisedWriter) InsertSeriesPoints(context.Context, []contracts.SeriesPoint) error { return nil }

func (w revisedWriter) UpsertSeriesPoints(_ context.Context, rows []contracts.SeriesPoint, _ string) (seriesdef.WriteCount, error) {
	for _, r := range rows {
		w[r.SeriesID+" "+r.ObservationDate.Format(dayLayout)] = *r.Value
	}
	return seriesdef.WriteCount{}, nil
}

// The daily run fetches the last days again although they are stored, so a revised value replaces the old one.
func TestSeriesRevisionStillRefetched(t *testing.T) {
	t.Parallel()
	src, w := &revisedSource{value: 1}, revisedWriter{}
	clk := clockwork.NewFakeClockAt(time.Date(2026, 12, 23, 23, 0, 0, 0, time.UTC))
	j, err := NewWithObservations(src, nil, observationmem.NewMemory(nil), w, clk)
	if err != nil {
		t.Fatal(err)
	}
	keys := []contracts.ExpectedKey{{DatasetID: seriesDatasetID, SubjectKey: "DFF"}, {DatasetID: seriesDatasetID, SubjectKey: "CPIAUCNS"}}
	if res := j.Run(t.Context(), "2026-12-23", keys); res.Err != nil {
		t.Fatal(res.Err)
	}
	src.value = 2
	if res := j.Run(t.Context(), "2026-12-23", keys); res.Err != nil {
		t.Fatal(res.Err)
	}
	// 14 days back for the windowed series, 460 for the long one.
	for _, point := range []string{"DFF 2026-12-09", "DFF 2026-12-23", "CPIAUCNS 2025-09-19", "CPIAUCNS 2026-12-23"} {
		if got := w[point]; got != 2 {
			t.Errorf("%s = %v, want the revised value 2", point, got)
		}
	}
}

// The catch-up never asks fred_series, so the series that keep no fill progress are filled by the daily run alone: a
// hole in the last 14 days of WALCL and WDTGAL, in the last 460 days of the others.
func TestDailyRunFillsSeriesWithoutContract(t *testing.T) {
	t.Parallel()
	w := revisedWriter{}
	clk := clockwork.NewFakeClockAt(time.Date(2026, 12, 23, 23, 0, 0, 0, time.UTC))
	j, err := NewWithObservations(&revisedSource{value: 1}, nil, observationmem.NewMemory(nil), w, clk)
	if err != nil {
		t.Fatal(err)
	}
	holes := map[string]string{"WALCL": "2026-12-09", "WDTGAL": "2026-12-09"}
	for _, id := range []string{"A191RL1Q225SBEA", "DFEDTARL", "DFEDTARU", "TLAACBW027SBOG", "WLCFLPCL", "WLFN",
		"WLRRAFOIAL", "WLRRAL", "WRBWFRBL", "WRESBAL"} {
		holes[id] = "2025-10-01"
	}
	var keys []contracts.ExpectedKey
	for id := range holes {
		keys = append(keys, contracts.ExpectedKey{DatasetID: seriesDatasetID, SubjectKey: id})
	}
	if res := j.Run(t.Context(), "2026-12-23", keys); res.Err != nil {
		t.Fatal(res.Err)
	}
	for id, day := range holes {
		if _, ok := w[id+" "+day]; !ok {
			t.Errorf("%s of %s not fetched", id, day)
		}
	}
}
