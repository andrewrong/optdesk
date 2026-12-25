package main

import (
	"encoding/csv"
	"os"
	"slices"
	"strconv"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// seedHoliday stores every contract point up to fwDue and then the rows of rd.series_point_r1 captured around the
// holiday of 2026-01-19 (testdata/series_point_holiday.txt): VIXCLS has a value that day, DGS10 is stored no_value.
func seedHoliday(t *testing.T, w *swWorld) {
	t.Helper()
	w.seedSeries(t, func(string, contracts.Day) bool { return false })
	f, err := os.Open("testdata/series_point_holiday.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	r := csv.NewReader(f)
	r.Comma = '\t'
	rows, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows[1:] {
		id, day := row[0], contracts.Day(row[1])
		p := swPoint(id, day, 0)
		switch row[3] {
		case "present":
			v, err := strconv.ParseFloat(row[2], 64)
			if err != nil {
				t.Fatal(err)
			}
			p.Value = &v
		case "no_value":
			p.Value, p.Status = nil, "no_value"
			w.source.lacks[day] = true
		default:
			t.Fatalf("status %q", row[3])
		}
		w.store.put(p)
	}
}

// wantFilled fails when the pass asked anything or keeps a gap for one of the series.
func wantFilled(t *testing.T, w *swWorld, ids ...string) {
	t.Helper()
	if got := w.requests("fred_series"); !slices.Equal(got, []string{}) {
		t.Fatalf("requests %v, want none", got)
	}
	for _, id := range ids {
		if p := w.progress.of(swDataset, id); p.GapFrom != "" || p.DoneThrough < "2026-12-01" {
			t.Fatalf("progress of %s %+v", id, p)
		}
	}
}

func TestSeriesNoValueDayIsNotGap(t *testing.T) {
	t.Parallel()
	// covers: A1
	w := newSW(t, fredJob(t))
	seedHoliday(t, w)
	w.turn(t)
	wantFilled(t, w, "DGS10")
}

func TestSeriesHolidayDiffersPerSeries(t *testing.T) {
	t.Parallel()
	// covers: A2
	w := newSW(t, fredJob(t))
	seedHoliday(t, w)
	w.turn(t)
	wantFilled(t, w, "DGS10", "VIXCLS")
}
