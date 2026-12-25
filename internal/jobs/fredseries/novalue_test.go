package fredseries

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// noValueOn is the DGS10 point FRED writes as a dot: observed on day, without a value.
func noValueOn(day string) contracts.SeriesPoint {
	p := valOn(0, day)
	p.Value, p.Status = nil, "no_value"
	return p
}

func TestRunDayNoValueEndsKey(t *testing.T) {
	t.Parallel()
	// covers: A3
	// The answer of 2026-01-19 as rd.series_point_r1 holds it: DGS10 has a value on the 16th and none on the 19th.
	src := &fakeSource{results: []fetchResult{{points: []contracts.SeriesPoint{valOn(4.24, "2026-01-16"), noValueOn("2026-01-19")}}}}
	w := &fakeWriter{}
	j, err := New(src, w, fakeClock{})
	if err != nil {
		t.Fatal(err)
	}
	res := j.Run(context.Background(), "2026-01-19", keys)
	if res.Err == nil || res.Err.Kind() != contracts.NoValue {
		t.Fatalf("err = %v, want a no_value error", res.Err)
	}
	if res.Returned != 2 || len(w.calls) != 1 || len(w.calls[0]) != 2 {
		t.Fatalf("result %+v, writes %v", res, w.calls)
	}
}

func TestRunDayAbsentStaysOpen(t *testing.T) {
	t.Parallel()
	for name, points := range map[string][]contracts.SeriesPoint{
		"only earlier days": {valOn(4.24, "2026-01-16")},
		"earlier no_value":  {noValueOn("2026-01-16")},
		"nothing":           nil,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			j, err := New(&fakeSource{results: []fetchResult{{points: points}}}, &fakeWriter{}, fakeClock{})
			if err != nil {
				t.Fatal(err)
			}
			res := j.Run(context.Background(), "2026-01-19", keys)
			if res.Err != nil || res.Usable != 0 {
				t.Fatalf("result = %+v", res)
			}
		})
	}
}
