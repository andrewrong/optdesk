package computefigures

import (
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// pastSessions is how many sessions back the forecast of the error is made.
const pastSessions = 20

// isVolID is true for the id of one of the six figures of the vol step.
func (j *job) isVolID(id string) bool {
	switch id {
	case j.m.Rv20, j.m.Rv60, j.m.Rv120, j.m.VolForecast, j.m.VolEdge, j.m.VolForecastErr:
		return id != ""
	}
	return false
}

// volIDs are the ids the vol step plans for a name; market.rv20 is planned by runRv20 for an index name.
func (j *job) volIDs(name string) []string {
	ids := []string{j.m.Rv60, j.m.Rv120, j.m.VolForecast, j.m.VolEdge, j.m.VolForecastErr}
	if slices.Contains(j.m.Rv20Indices, name) {
		return ids
	}
	return append([]string{j.m.Rv20}, ids...)
}

// volGroup is the planned vol targets of one subject by figure id.
type volGroup struct {
	subj subject
	by   map[string]target
}

// runVol reads the closes of each subject once and stores the figures planned for it: rv20, rv60 and rv120 with
// HistoricalVol, the forecast, the edge against the stored market.iv_ibkr of the day, and the forecast error
// (the forecast of 20 sessions ago, each part called with the day of that session, less today's rv20). A missing
// part gives a stored missing reading, never a fill.
func (r *runState) runVol(ts []target) {
	var groups []*volGroup
	idx := map[string]*volGroup{}
	for _, t := range ts {
		g := idx[t.subj.name]
		if g == nil {
			g = &volGroup{subj: t.subj, by: map[string]target{}}
			idx[t.subj.name] = g
			groups = append(groups, g)
		}
		g.by[t.rule.ID] = t
	}
	for _, g := range groups {
		if r.ctx.Err() != nil {
			r.failStore(r.ctx.Err())
			return
		}
		r.volSubject(g)
	}
}

func (r *runState) volSubject(g *volGroup) {
	m := r.j.m
	rows, err := r.j.stores.PriceBars.PriceBars(r.ctx, g.subj.id, basisTrades, shiftDay(r.day, -r.j.windowDays(m.VolForecastErr, tablePriceBar)), r.day)
	if err != nil {
		r.failStore(fmt.Errorf("computefigures: price bars of %s: %w", g.subj.name, err))
		return
	}
	closes := make(compute.Series, 0, len(rows))
	lines := make([]string, 0, len(rows))
	for _, row := range rows {
		v, perr := strconv.ParseFloat(row.Close, 64)
		if perr != nil {
			v = 0 // the core answers bad_input for a close that is not above zero
		}
		d := dayOf(row.SessionDay)
		closes = append(closes, compute.Point{Day: d, Value: v})
		lines = append(lines, string(d)+"|"+row.Close)
	}
	barIn := input{table: tablePriceBar, keys: []string{strconv.FormatInt(g.subj.id, 10) + "|" + basisTrades}}
	got := map[string]held{}
	r.haveBars(got, g.subj.name, newestClose(closes), shiftDay(r.day, -r.j.rule[m.Rv20].MaxAgeDays))
	blend := []string{m.Rv20, m.Rv60, m.Rv120, m.VolForecast}
	depth := r.j.depthOf(m.Rv20, m.Rv60, m.Rv120)
	// due gives the target of id and its input hash when the figure is planned and its inputs changed.
	due := func(id string, depth int, extra []string, rules ...string) (target, string, bool) {
		t, ok := g.by[id]
		if !ok {
			return target{}, "", false
		}
		t.needs = r.needs(t, got)
		hash, ok := r.barsHash(g.subj.id, lines, depth, extra, rules...)
		return t, hash, ok && !r.unchanged(t, hash)
	}
	// parts computes the three windows once, when the first figure that needs them is due.
	var computed []compute.Figure
	parts := func() []compute.Figure {
		if computed == nil {
			for _, id := range []string{m.Rv20, m.Rv60, m.Rv120} {
				computed = append(computed, r.j.figs.HistoricalVol(id, closes, r.day))
			}
		}
		return computed
	}
	for i, id := range []string{m.Rv20, m.Rv60, m.Rv120} {
		if t, hash, ok := due(id, r.j.depthOf(id), nil, id); ok {
			r.store(t, parts()[i], hash, []input{barIn}, hvParams(t.rule))
		}
	}
	if t, hash, ok := due(m.VolForecast, depth, nil, blend...); ok {
		rv := parts()
		forecast := r.j.figs.Combine(m.VolForecast, rv, r.day)
		r.store(t, forecast, hash, []input{barIn}, volParams(t.rule,
			[]dayParam{{"rv20_day", rv[0].DataDay}, {"rv60_day", rv[1].DataDay}, {"rv120_day", rv[2].DataDay}}))
	}
	if _, ok := g.by[m.VolEdge]; ok {
		r.volEdge(g, got, due, parts, barIn, depth)
	}
	// error: the forecast of 20 sessions ago less today's rv20
	if t, hash, ok := due(m.VolForecastErr, depth+pastSessions, nil, append(blend, m.VolForecastErr)...); ok {
		past := r.pastForecast(closes)
		rv20 := parts()[0]
		f := r.j.figs.Combine(m.VolForecastErr, []compute.Figure{past, rv20}, r.day)
		r.store(t, f, hash, []input{barIn}, volParams(t.rule,
			[]dayParam{{"forecast_day", past.DataDay}, {"rv20_day", rv20.DataDay}}))
	}
}

// dueFunc gives the target of a planned vol figure and its input hash when its inputs changed.
type dueFunc func(id string, depth int, extra []string, rules ...string) (target, string, bool)

// volEdge stores the edge of a subject: the implied volatility of the day less the forecast.
func (r *runState) volEdge(g *volGroup, got map[string]held, due dueFunc, parts func() []compute.Figure,
	barIn input, depth int,
) {
	m := r.j.m
	imp, line, reason, found := r.impliedOf(g.subj.name)
	if !found {
		line = "implied|" + string(reason)
	}
	ivKey := m.IvIbkr + "|" + kindUnderlying + "|" + g.subj.name
	got[datasetReadings+"|"+ivKey] = held{lacking: !found, unreliable: !found && reason == compute.BadInput}
	t, hash, ok := due(m.VolEdge, depth, []string{"input|" + ivKey, line},
		m.Rv20, m.Rv60, m.Rv120, m.VolForecast, m.VolEdge)
	if !ok {
		return
	}
	forecast := r.j.figs.Combine(m.VolForecast, parts(), r.day)
	if !found {
		r.store(t, r.missing(t, reason, ""), hash, []input{barIn},
			volParams(t.rule, []dayParam{{"forecast_day", forecast.DataDay}}))
		return
	}
	f := r.j.figs.Combine(m.VolEdge, []compute.Figure{imp, forecast}, r.day)
	r.store(t, f, hash, []input{barIn, {table: tableReadings, keys: []string{ivKey}}}, volParams(t.rule,
		[]dayParam{{"implied_day", imp.DataDay}, {"forecast_day", forecast.DataDay}}))
}

// pastForecast is the forecast the same method gives on the closes up to 20 sessions ago: HistoricalVol for the
// three windows on closes 0 to n-21, each called with the day of close n-21, then Combine with the same day.
func (r *runState) pastForecast(closes compute.Series) compute.Figure {
	m := r.j.m
	var past compute.Series
	if len(closes) > pastSessions {
		past = closes[:len(closes)-pastSessions]
	}
	d := r.day
	if len(past) > 0 {
		d = past[len(past)-1].Day
	}
	parts := make([]compute.Figure, 0, 3)
	for _, id := range []string{m.Rv20, m.Rv60, m.Rv120} {
		parts = append(parts, r.j.figs.HistoricalVol(id, past, d))
	}
	return r.j.figs.Combine(m.VolForecast, parts, d)
}

// impliedOf is the ok market.iv_ibkr reading dated the as-of day as a figure, and its row line for the hash; without
// one, why there is none.
func (r *runState) impliedOf(name string) (compute.Figure, string, compute.Reason, bool) {
	rows, err := r.j.stores.Readings.LatestReadings(r.ctx, r.j.m.IvIbkr, kindUnderlying, name, r.day, r.day)
	if err != nil {
		r.failStore(fmt.Errorf("computefigures: %s readings: %w", r.j.m.IvIbkr, err))
		return compute.Figure{}, "", compute.NoInput, false
	}
	for _, rec := range slices.Backward(rows) {
		if rec.State != "ok" || rec.Value == nil || dayOf(rec.Day) != r.day {
			continue
		}
		v, perr := strconv.ParseFloat(*rec.Value, 64)
		if perr != nil {
			continue
		}
		return compute.Figure{ID: r.j.m.IvIbkr, Version: rec.Version, Subject: name, Day: r.day, DataDay: r.day,
			Value: v, Status: compute.StatusOK, Observations: 1}, string(r.day) + "|" + *rec.Value, "", true
	}
	return compute.Figure{}, "", noImplied(rows, r.day), false
}

// dayParam is the day of one part of a combined reading.
type dayParam struct {
	name string
	day  contracts.Day
}

// volParams is data_day, observations and the day of each part that has one.
func volParams(rule compute.Rule, days []dayParam) paramsOf {
	return func(f compute.Figure) []param {
		ps := parameters(rule, false, f)
		for _, d := range days {
			if d.day != "" {
				v := string(d.day)
				ps = append(ps, param{name: d.name, tag: &v})
			}
		}
		return ps
	}
}

// volRuleIDs are the ids of the six figures of the vol step less market.rv20, which the job always loads; an
// empty manifest key is an error.
func (j *job) volRuleIDs() ([]string, error) {
	ids := []string{j.m.Rv60, j.m.Rv120, j.m.VolForecast, j.m.VolEdge, j.m.VolForecastErr}
	if slices.Contains(ids, "") {
		return nil, errors.New("computefigures: manifest: no vol ids")
	}
	return ids, nil
}
