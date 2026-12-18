package macro_page

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/andrewrong/optdesk/internal/store/vol"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// Design: docs/design/macro-page-v2.md#decisions 5, 6 and 10.

const (
	// changeBack is the number of observations a daily change looks back.
	changeBack = 5
	// groupLookbackDays is how far before the page day a grouped series is read: a monthly series needs two points.
	groupLookbackDays = 120

	unitPercent = "percent"
	unitIndex   = "index_points"
	unitJPY     = "jpy_per_usd"
)

// Group is one group of the Indicators card: Key is rates, credit or dollar_japan, Indicators its rows in order.
type Group struct {
	Key        string
	Indicators []Indicator
}

// seriesSpec is how the producer prints a series: its unit, whether it is monthly or weekly, and its Chinese hint.
type seriesSpec struct {
	unit    string
	name    string
	monthly bool
	weekly  bool
	// weeklyData marks a series observed once a week: its change looks back weeks, not trading days.
	weeklyData bool
	hint       string
}

// seriesSpecs is the one table of the grouped series. A series not in it is a daily percent series without a hint.
var seriesSpecs = map[string]seriesSpec{
	"DFF":             {unit: unitPercent, name: nameDFF, hint: hintDFF},
	"DGS3MO":          {unit: unitPercent, name: nameDGS3MO, hint: hintTbill},
	"DGS2":            {unit: unitPercent, name: nameDGS2, hint: hintDGS2},
	"DGS10":           {unit: unitPercent, name: nameDGS10, hint: hintDGS10},
	"T10Y2Y":          {unit: unitPercent, name: nameT10Y2Y, hint: hintT10Y2Y},
	"T10Y3M":          {unit: unitPercent, name: nameT10Y3M, hint: hintT10Y3M},
	"T10YIE":          {unit: unitPercent, name: nameT10YIE, hint: hintT10YIE},
	"BAMLH0A0HYM2":    {unit: unitPercent, name: nameHY, hint: hintHySpread},
	"NFCI":            {unit: unitIndex, name: nameNFCI, weekly: true, weeklyData: true, hint: hintNFCI},
	"DTWEXBGS":        {unit: unitIndex, name: nameDXY, weekly: true, hint: hintDTWEXBGS},
	"DEXJPUS":         {unit: unitJPY, name: nameUSDJPY, weekly: true, hint: hintDEXJPUS},
	"IRLTLT01JPM156N": {unit: unitPercent, name: nameJGB10, monthly: true, hint: hintIRLTJP},
}

type obsPoint struct {
	day   time.Time
	value float64
	// source is where the value came from when it was read through the priority reader, else empty.
	source vol.Source
}

// observations returns the points of rows with a value that were published by d, one per observation day, oldest first.
func observations(rows []contracts.SeriesPoint, d time.Time) []obsPoint {
	kept := map[string]contracts.SeriesPoint{}
	for _, p := range rows {
		if p.RealtimeStart.After(d) {
			continue
		}
		k := p.ObservationDate.Format(dayLayout)
		if cur, ok := kept[k]; !ok || p.RealtimeStart.After(cur.RealtimeStart.Time) {
			kept[k] = p
		}
	}
	out := make([]obsPoint, 0, len(kept))
	for _, p := range kept {
		if p.Value != nil {
			out = append(out, obsPoint{day: p.ObservationDate.Time, value: *p.Value})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].day.Before(out[j].day) })
	return out
}

// valueText prints v with its unit: a percent as the page prints it today, a level with two decimals.
func valueText(v float64, unit string) string {
	switch unit {
	case unitPercent:
		return strconv.FormatFloat(v, 'f', -1, 64) + "%"
	case unitJPY:
		return strconv.FormatFloat(v, 'f', 2, 64) + unitTextJPY
	default:
		return strconv.FormatFloat(v, 'f', 2, 64)
	}
}

// changeText is the change of the last point against the one back observations earlier, "" when that point is missing.
func changeText(obs []obsPoint, back int, unit, words string) string {
	if len(obs) <= back {
		return ""
	}
	delta := obs[len(obs)-1].value - obs[len(obs)-1-back].value
	sign := ""
	if delta > 0 {
		sign = "+"
	}
	text := sign + strconv.FormatFloat(delta, 'f', 2, 64)
	switch unit {
	case unitPercent:
		text += unitTextPP
	case unitJPY:
		text += unitTextJPY
	default:
		text += unitTextPoints
	}
	return text + textVs + words
}

// changeOf is the change text of a series: five observations back for a daily one, the previous point for a monthly one.
func changeOf(obs []obsPoint, sp seriesSpec) string {
	if sp.monthly {
		return changeText(obs, 1, sp.unit, wordsPrevMonth)
	}
	return changeText(obs, changeBack, sp.unit, backWords(sp.weeklyData))
}

// backWords names the lookback of a change of changeBack observations in the unit of the series.
func backWords(weekly bool) string {
	if weekly {
		return words5Weeks
	}
	return words5Days
}

// nameOf is the Chinese name of a grouped series from the table; the caller's own name is kept for a series not in it.
func nameOf(ind Indicator, sp seriesSpec) string {
	if sp.name != "" {
		return sp.name
	}
	return ind.Name
}

func specOf(id string) seriesSpec {
	if sp, ok := seriesSpecs[id]; ok {
		return sp
	}
	return seriesSpec{unit: unitPercent}
}

// readObs reads id from back days before d through d and returns its observations. An error is wrapped with the id.
func readObs(ctx context.Context, r store.SeriesReader, id string, d time.Time, back int) ([]obsPoint, error) {
	from := contracts.Day(d.AddDate(0, 0, -back).Format(dayLayout))
	pts, err := r.SeriesPoints(ctx, id, from, contracts.Day(d.Format(dayLayout)))
	if err != nil {
		return nil, fmt.Errorf("macro_page: read %s: %w", id, err)
	}
	return observations(pts, d), nil
}

// groupDay is the day of the latest point of a grouped series.
type groupDay struct {
	id      string
	name    string
	day     time.Time
	monthly bool
	weekly  bool
	late    bool
}

// buildGroups reads the series of every group and returns their rows in order, and the day of each series that has a
// point. An error of a read is an error.
func buildGroups(ctx context.Context, r store.SeriesReader, groups []Group, d time.Time, late lateness) ([]indicatorRow, []groupDay, error) {
	var rows []indicatorRow
	var days []groupDay
	for _, g := range groups {
		for _, ind := range g.Indicators {
			obs, err := readObs(ctx, r, ind.SeriesID, d, groupLookbackDays)
			if err != nil {
				return nil, nil, err
			}
			isLate := len(obs) > 0 && late.stale(ind.SeriesID, obs[len(obs)-1].day)
			rows = append(rows, groupRow(g.Key, ind, obs, isLate))
			if len(obs) > 0 {
				sp := specOf(ind.SeriesID)
				days = append(days, groupDay{ind.SeriesID, nameOf(ind, sp), obs[len(obs)-1].day, sp.monthly, sp.weekly, isLate})
			}
		}
	}
	return rows, days, nil
}

// groupRow is one row of a group: the old fields of row plus group, change, data day and hint.
func groupRow(key string, ind Indicator, obs []obsPoint, late bool) indicatorRow {
	sp := specOf(ind.SeriesID)
	out := indicatorRow{Name: nameOf(ind, sp), SourceText: ind.SourceText, Group: key, Hint: sp.hint}
	if ind.DetailHref != "" {
		h := ind.DetailHref
		out.DetailHref = &h
	}
	if len(obs) == 0 {
		out.Latest = gap{Reason: "no_data", Text: textNoDataYet}
		out.Status, out.Label = "missing", "n/a"
		return out
	}
	last := obs[len(obs)-1]
	out.Latest = figure{Value: last.value, Text: valueText(last.value, sp.unit), Unit: sp.unit}
	day := last.day.Format(dayLayout)
	out.DataDay = &day
	if c := changeOf(obs, sp); c != "" {
		out.ChangeText = &c
	}
	if late {
		out.Status, out.Label = "late", labelLate
	} else {
		out.Status, out.Label = "good", labelOnTime
	}
	return out
}
