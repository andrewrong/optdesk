package main

import (
	"context"
	"slices"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/coverage"
)

// scCoverage is cuCoverage that names the missing series of the gap cells.
type scCoverage struct {
	cuCoverage
	missing []string
	// unlisted are the missing keys past the ones the view names (it lists 20 at most).
	unlisted int
}

func (c scCoverage) Cells(ctx context.Context, from, to contracts.Day) ([]coverage.Cell, error) {
	cells, err := c.cuCoverage.Cells(ctx, from, to)
	for i := range cells {
		if cells[i].Dataset == swDataset && cells[i].Missing > 0 {
			cells[i].Missing, cells[i].MissingKeys = len(c.missing)+c.unlisted, c.missing
		}
	}
	return cells, err
}

func TestCatchUpSkipsSeriesAndIV(t *testing.T) {
	t.Parallel()
	// covers: A5
	// the view names 20 missing keys at most, here of the 22 daily series
	listed := []string{"BAA10Y", "BAMLC0A0CM", "BAMLH0A0HYM2", "DEXJPUS", "DFF", "DGS10", "DGS2", "DGS3MO", "DTWEXBGS",
		"IORB", "RPONTTLD", "RRPONTSYD", "RVXCLS", "SOFR", "SOFR99", "SP500", "T10Y2Y", "T10Y3M", "T10YIE", "VIXCLS"}
	for name, c := range map[string]struct {
		missing  []string
		unlisted int
		off      bool
		want     bool
	}{
		"series with progress": {missing: []string{"CPIAUCNS", "DGS10"}},
		"series without a contract": {missing: []string{"A191RL1Q225SBEA", "DFEDTARL", "DFEDTARU", "DGS10", "TLAACBW027SBOG",
			"WALCL", "WDTGAL", "WLCFLPCL", "WLFN", "WLRRAFOIAL", "WLRRAL", "WRBWFRBL", "WRESBAL"}},
		"more keys than the view names": {missing: listed, unlisted: 1},
		"fill pass off":                 {missing: []string{"DGS10"}, off: true, want: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newSW(t, fredJob(t))
			if c.off {
				w.host.setFillPass(nil)
			}
			w.host.cov = scCoverage{missing: c.missing, unlisted: c.unlisted, days: cuDays,
				gap: map[string]coverage.State{swDataset: coverage.StateMissing, ivwData: coverage.StateMissing}}

			w.host.catchUpPass(t.Context())

			if got := w.requests("fred_series"); (len(got) > 0) != c.want {
				t.Errorf("fred_series asked %v, want asked = %v", got, c.want)
			}
			if got := w.requests("iv_history"); (len(got) > 0) != c.want {
				t.Errorf("iv_history asked %v, want asked = %v", got, c.want)
			}
			// the other figures of the readings keep the old pass
			if got := w.requests("compute_figures"); len(got) == 0 {
				t.Errorf("compute_figures not asked")
			}
		})
	}
}

// The weekly scan audits the done days of the series and the implied volatility too: a lost day is asked again.
func TestFillPassWeeklyAuditOfSeriesAndIV(t *testing.T) {
	t.Parallel()
	// covers: A1
	const lost = contracts.Day("2026-10-16")
	readings := &ivwStore{rows: map[contracts.Day]contracts.ReadingRecord{}}
	readings.seed(fwDays("2026-09-01", fwDue)...)
	w := newSW(t, func(w *swWorld) []contracts.Job {
		return append(fredJob(t)(w), ivJob(t, readings)(w)...)
	})
	w.seedSeries(t, func(string, contracts.Day) bool { return false })
	w.turn(t)
	if got := append(w.requests("fred_series"), w.requests("iv_history")...); len(got) != 0 {
		t.Fatalf("requests %v with nothing missing", got)
	}
	delete(w.store.points["DGS10"], lost)
	delete(readings.rows, lost)
	w.host.setContractPass(contractPass{obs: w.store, sessions: fwCalendar{}, scanLedger: &fwScanLedger{}, scanWeekday: fwNow.Weekday()})

	if err := w.host.weeklyScan(t.Context()); err != nil {
		t.Fatal(err)
	}
	w.turn(t)
	if got, want := w.requests("fred_series"), []string{"fred_series " + string(lost)}; !slices.Equal(got, want) {
		t.Fatalf("requests %v, want %v", got, want)
	}
	if got, want := w.requests("iv_history"), []string{"iv_history " + string(lost)}; !slices.Equal(got, want) {
		t.Fatalf("requests %v, want %v", got, want)
	}
}
