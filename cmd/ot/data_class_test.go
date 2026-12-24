package main

import (
	"testing"
)

// covers: A1
func TestEveryDatasetHasOneClass(t *testing.T) {
	t.Parallel()
	used := map[dataKey]bool{}
	for _, r := range jobTable {
		datasets := dataHealthManifests[r.ID].datasets
		if len(datasets) == 0 { // a job of dataHealthNoLedger: its datasets are named in the class table only
			for k := range dataClasses {
				if k.job == baseIDOf(r.ID) {
					datasets = append(datasets, k.dataset)
				}
			}
			if len(datasets) == 0 {
				t.Errorf("%s: no dataset has a class", r.ID)
			}
		}
		for _, ds := range datasets {
			used[dataKey{baseIDOf(r.ID), ds}] = true
			if c := classOf(r.ID, ds); c < classBackfill || c > classDerived {
				t.Errorf("(%s, %s) has no class", r.ID, ds)
			}
		}
	}
	for k := range dataClasses {
		if !used[k] {
			t.Errorf("class of %v, which no job of jobTable writes", k)
		}
	}
	for _, c := range []struct {
		job, dataset string
		want         dataClass
	}{
		{"bars_refresh_jp", "obs.price_bar", classBackfill},
		{"iv_history", "readings.reading", classBackfill},
		{"compute_figures", "readings.reading", classDerived},
		{"account_capture", "account.capture", classLive},
		{"statement_capture", "account.capture", classBackfill},
		{"option_eod_jp", "obs.option_eod_jp", classLive},
		{"spot_refresh_us", "obs.spot_price", classLive},
		{"fx_intraday", "obs.fx_rate", classLive},
		{"option_open_plan", "plan.option_open_item", classLatest},
		{"data_check", "datacheck.run", classDerived},
	} {
		if got := classOf(c.job, c.dataset); got != c.want {
			t.Errorf("class of (%s, %s) = %d, want %d", c.job, c.dataset, got, c.want)
		}
	}
}
