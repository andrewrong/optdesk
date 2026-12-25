package computefigures

import (
	"fmt"
	"strings"

	"github.com/andrewrong/optdesk/internal/compute"
)

// easeSeriesIDs are the series of compute.EaseSeries in the order of its fields. runEase places the series of
// [ease] into those fields by position, so the manifest must list exactly these ids in this order.
var easeSeriesIDs = []string{"WALCL", "WDTGAL", "RRPONTSYD", "DGS10", "DFF", "SP500", "BAMLH0A0HYM2"}

// checkEaseSpec requires the [ease] table to name the figure and the seven series in the order of the fields,
// so that a reordered manifest cannot feed one series as another.
func checkEaseSpec(e easeSpec) error {
	if e.ID == "" || len(e.Series) != len(easeSeriesIDs) {
		return fmt.Errorf("computefigures: manifest: [ease] needs an id and %d series", len(easeSeriesIDs))
	}
	for i, id := range easeSeriesIDs {
		if e.Series[i] != id {
			return fmt.Errorf("computefigures: manifest: [ease] series %d is %q, want %q", i, e.Series[i], id)
		}
	}
	return nil
}

// isEaseKey is true for the key of the ease figure; it is never a [[market]] key.
func (j *job) isEaseKey(name, subj string) bool {
	return j.ease != nil && name == j.m.Ease.ID && subj == j.m.Ease.Series[0]
}

// runEase reads the seven series, asks the Ease for the figure and stores it. A failed read stores nothing and
// stops no other key.
func (r *runState) runEase(t target) {
	if r.ctx.Err() != nil {
		r.failStore(r.ctx.Err())
		return
	}
	from := shiftDay(r.day, -r.j.windowDays(t.rule.ID, tableSeriesPoint))
	got := make([]compute.Series, len(r.j.m.Ease.Series))
	var lines []string
	for i, id := range r.j.m.Ease.Series {
		pts, err := r.j.stores.Series.SeriesPoints(r.ctx, id, from, r.day)
		if err != nil {
			r.failStore(fmt.Errorf("computefigures: series %s: %w", id, err))
			return
		}
		got[i] = r.j.ops.FromSeriesPoints(pts)
		for _, p := range got[i] {
			lines = append(lines, id+"|"+string(p.Day)+"|"+fnum(p.Value))
		}
	}
	series := compute.EaseSeries{WALCL: got[0], WDTGAL: got[1], RRPONTSYD: got[2], DGS10: got[3], DFF: got[4],
		SP500: got[5], BAMLH0A0HYM2: got[6]}
	t.needs = r.needs(t, r.easeHeld(t, got))
	lines = append(lines, "input|"+strings.Join(r.j.m.Ease.Series, "|"))
	hash := r.j.inputHash(lines, t.rule.ID)
	if r.unchanged(t, hash) {
		return
	}
	ef := r.j.ease.Ease(t.rule.ID, series, r.day)
	r.store(t, ef.Figure, hash, []input{{table: tableSeriesPoint, keys: r.j.m.Ease.Series}}, easeParams(ef))
}

// easeInputs says, per series of easeSeriesIDs, the part it feeds. A part of several series accepts an older point
// of each (WALCL is weekly); the part of one series judges its age itself, so any point before the day may be the
// one it lacks.
var easeInputs = []struct {
	part  string
	alone bool
}{
	{part: "net_liquidity"}, {part: "net_liquidity"}, {part: "net_liquidity"},
	{part: "us10y", alone: true}, {part: "fed_funds"}, {part: "fed_funds"}, {part: "hy_oas", alone: true},
}

// easeHeld is what the store holds of the series of the ease figure, got in the order of easeSeriesIDs.
func (r *runState) easeHeld(t target, got []compute.Series) map[string]held {
	have := map[string]held{}
	for i, id := range r.j.m.Ease.Series {
		floor := r.oldestAccepted(t)
		if easeInputs[i].alone {
			floor = r.day
		}
		haveSeries(have, id, got[i], floor)
		h := have[tableSeriesPoint+"|"+id]
		h.part = easeInputs[i].part
		have[tableSeriesPoint+"|"+id] = h
	}
	return have
}

// easeParams is the parameter list of an ease reading: the band when the value is ok, and per input its
// data_day, figure and score when present or its reason when missing.
func easeParams(ef compute.EaseFigure) paramsOf {
	return func(f compute.Figure) []param {
		tag := func(name, v string) param { return param{name: name, tag: &v} }
		num := func(name string, v float64) param { return param{name: name, num: &v} }
		var ps []param
		if f.Status == compute.StatusOK && ef.Band != "" {
			ps = append(ps, tag("band", string(ef.Band)))
		}
		for _, p := range ef.Parts {
			if p.Status == compute.StatusOK {
				ps = append(ps, tag(p.Input+".data_day", string(p.DataDay)), num(p.Input+".figure", p.Figure),
					num(p.Input+".score", p.Score))
			} else {
				ps = append(ps, tag(p.Input+".reason", string(p.Reason)))
			}
		}
		return ps
	}
}
