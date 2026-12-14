package liquiditystate_test

import (
	"slices"
	"sort"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/fundingcalapi"
	api "github.com/andrewrong/optdesk/internal/compute/liquiditystateapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

const (
	fxFrom = "2026-06-01"
	fxAsOf = "2026-10-09" // a Friday
)

// fixture is a quiet market: SOFR one basis point over IORB, no SRF, small RRP, on every weekday
// from fxFrom to fxAsOf. Tests overwrite single days. Calendar: the quarter end 2026-09-30 and
// the days around it.
type fixture struct {
	vals      map[string]map[string]float64
	asOf      string
	labels    map[string][]fundingcalapi.Label
	extraDays []string
}

func newFixture() *fixture {
	f := &fixture{vals: map[string]map[string]float64{}, asOf: fxAsOf, labels: map[string][]fundingcalapi.Label{
		"2026-06-30": {"quarter_end"}, "2026-09-29": {"near_quarter_end"}, "2026-09-30": {"quarter_end"},
		"2026-10-01": {"near_quarter_end"}, "2026-10-02": {"near_quarter_end"},
	}}
	base := map[string]float64{api.SOFR: 4.16, api.IORB: 4.15, api.DFF: 4.13, api.DFEDTARU: 4.25,
		api.RPONTTLD: 0, api.RRPONTSYD: 1e9}
	for id, v := range base {
		f.vals[id] = map[string]float64{}
		for _, d := range f.days() {
			f.vals[id][d] = v
		}
	}
	return f
}

func (f *fixture) days() []string {
	var out []string
	for d, _ := time.Parse("2006-01-02", fxFrom); d.Format("2006-01-02") <= fxAsOf; d = d.AddDate(0, 0, 1) {
		if d.Weekday() != time.Saturday && d.Weekday() != time.Sunday {
			out = append(out, d.Format("2006-01-02"))
		}
	}
	return append(out, f.extraDays...)
}

// set puts SOFR on day as IORB plus bp basis points.
func (f *fixture) spread(day string, bp float64) {
	f.vals[api.SOFR][day] = f.vals[api.IORB][day] + bp/100
}

func (f *fixture) set(id, day string, v float64) { f.vals[id][day] = v }

// drop removes a whole series, or the points of a series after day when after is not empty.
func (f *fixture) drop(id, after string) {
	for d := range f.vals[id] {
		if after == "" || d > after {
			delete(f.vals[id], d)
		}
	}
}

func (f *fixture) input() api.Input {
	in := api.Input{Day: contracts.Day(f.asOf), Series: map[string]compute.Series{}}
	for _, d := range f.days() {
		in.BusinessDays = append(in.BusinessDays, contracts.Day(d))
	}
	for id, m := range f.vals {
		var s compute.Series
		for d, v := range m {
			s = append(s, compute.Point{Day: contracts.Day(d), Value: v})
		}
		sort.Slice(s, func(i, j int) bool { return s[i].Day < s[j].Day })
		in.Series[id] = s
	}
	in.Labels = func(d contracts.Day) ([]fundingcalapi.Label, error) { return f.labels[string(d)], nil }
	return in
}

// find returns the evidence of a rule on a day (any day when day is empty).
func find(r api.Result, rule, day string) (api.Evidence, bool) {
	i := slices.IndexFunc(r.Evidence, func(e api.Evidence) bool {
		return e.Rule == rule && (day == "" || string(e.Day) == day)
	})
	if i < 0 {
		return api.Evidence{}, false
	}
	return r.Evidence[i], true
}

// anyFired says whether some evidence of the rule fired.
func anyFired(r api.Result, rule string) bool {
	return slices.ContainsFunc(r.Evidence, func(e api.Evidence) bool { return e.Rule == rule && e.Fired })
}

func mustNoErr(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// extend moves the as-of day to asOf and fills the new weekdays with the value of the last day
// of the fixture's range for every series; spreads are set to bp.
func (f *fixture) extend(asOf string, bp float64) {
	last := fxAsOf
	f.asOf = asOf
	for d, _ := time.Parse("2006-01-02", last); d.Format("2006-01-02") <= asOf; d = d.AddDate(0, 0, 1) {
		s := d.Format("2006-01-02")
		if d.Weekday() == time.Saturday || d.Weekday() == time.Sunday || s <= last {
			continue
		}
		for _, m := range f.vals {
			m[s] = m[last]
		}
		f.spread(s, bp)
		f.extraDays = append(f.extraDays, s)
	}
}
