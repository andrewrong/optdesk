package main

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/observationmem"
)

// seriesFake serves stored points per series id.
type seriesFake struct {
	byID map[string][]contracts.SeriesPoint
}

func (s seriesFake) SeriesPoints(_ context.Context, id string, from, to contracts.Day) ([]contracts.SeriesPoint, error) {
	var out []contracts.SeriesPoint
	for _, p := range s.byID[id] {
		if d := contracts.Day(p.ObservationDate.Format(dayLayout)); d >= from && d <= to {
			out = append(out, p)
		}
	}
	return out, nil
}

func point(id, day, status string, v float64) contracts.SeriesPoint {
	d, _ := time.Parse(dayLayout, day)
	p := contracts.SeriesPoint{SeriesID: id, ObservationDate: types.SerializableDate{Time: d}, Status: status, Source: "fred"}
	if status == "present" {
		p.Value = &v
	}
	return p
}

// TestReopenExpiredIdempotent: keys the old ledger closed (expired, no_value) have no value in the store, so the gap
// function reopens them; running the command's two steps twice leaves the same rows and the same requests.
func TestReopenExpiredIdempotent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	cs, err := fredContracts()
	if err != nil {
		t.Fatal(err)
	}
	asOf := completeness.ObservationDay("2026-12-02")
	noValue := map[string]string{"DFF": "2026-11-27", "DGS2": "2026-11-30", "IRLTLT01JPM156N": "2026-10-01"}
	byID := map[string][]contracts.SeriesPoint{}
	for _, c := range cs {
		for _, k := range completeness.ExpectedKeys(c, asOf) {
			status := "present"
			if noValue[k.Subject] == string(k.Day) {
				status = "no_value"
			}
			byID[k.Subject] = append(byID[k.Subject], point(k.Subject, string(k.Day), status, 1.5))
		}
	}
	obs := observationmem.NewMemory(nil)
	now := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	var first []string
	for round := range 2 {
		if _, err := seedRaw(ctx, seriesFake{byID}, obs, cs, asOf, now); err != nil {
			t.Fatal(err)
		}
		reqs, err := gapRequests(ctx, obs, cs, asOf)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, r := range reqs {
			got = append(got, r.JobID+"@"+r.Day)
		}
		if round == 0 {
			first = got
		}
		want := []string{"fred_series@2026-10-01", "fred_series@2026-11-27", "fred_series@2026-11-30"}
		if !slices.Equal(got, want) || !slices.Equal(got, first) {
			t.Fatalf("round %d: requests = %v, want %v", round, got, want)
		}
	}
	rows, _ := obs.Raw(ctx, seriesDatasetIDForTest, "DFF", "2026-01-01", "2026-12-02")
	days := map[completeness.ObservationDay]int{}
	for _, r := range rows {
		days[r.Key.Day]++
	}
	for d, n := range days {
		if n != 1 {
			t.Fatalf("day %s has %d rows after two seeds", d, n)
		}
	}
	if _, ok := days["2026-11-27"]; ok {
		t.Fatal("a no_value point was copied as a value")
	}
}

const seriesDatasetIDForTest = "obs.series_point"
