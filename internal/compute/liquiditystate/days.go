package liquiditystate

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	api "github.com/andrewrong/optdesk/internal/compute/liquiditystateapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// row is one business day on or before the as-of day that has both SOFR and IORB.
type row struct {
	day      contracts.Day
	spreadBP float64 // SOFR minus IORB in basis points
	labels   []string
	calendar bool // the day carries a funding calendar label, near or own
}

// byDay indexes the points of each series by day.
func byDay(in api.Input) map[string]map[contracts.Day]float64 {
	out := map[string]map[contracts.Day]float64{}
	for id, s := range in.Series {
		m := make(map[contracts.Day]float64, len(s))
		for _, p := range s {
			m[p.Day] = p.Value
		}
		out[id] = m
	}
	return out
}

// buildRows lists the business days up to the as-of day with a spread, ascending.
func buildRows(in api.Input, vals map[string]map[contracts.Day]float64) ([]row, error) {
	if in.Labels == nil {
		return nil, fmt.Errorf("liquidity state: no funding calendar")
	}
	var rows []row
	for _, d := range in.BusinessDays {
		if d > in.Day {
			break
		}
		sofr, ok1 := vals[api.SOFR][d]
		iorb, ok2 := vals[api.IORB][d]
		if !ok1 || !ok2 {
			continue
		}
		ls, err := in.Labels(d)
		if err != nil {
			return nil, fmt.Errorf("funding calendar of %s: %w", d, err)
		}
		r := row{day: d, spreadBP: math.Round((sofr-iorb)*1e6) / 1e4, calendar: len(ls) > 0}
		for _, l := range ls {
			r.labels = append(r.labels, string(l))
		}
		rows = append(rows, r)
	}
	return rows, nil
}

// lastNonCalendar is the newest n rows that carry no calendar label, ascending.
func lastNonCalendar(rows []row, n int) []row {
	var out []row
	for i := len(rows) - 1; i >= 0 && len(out) < n; i-- {
		if !rows[i].calendar {
			out = append([]row{rows[i]}, out...)
		}
	}
	return out
}

func num(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// seasonalEvidence lists the calendar days since the start of the window whose spread is above
// the threshold. A jump is seasonal (Fired) when the spread is back at or under the threshold
// within RevertDays business days after it.
func seasonalEvidence(r Rules, rows []row, window []row) []api.Evidence {
	if len(window) == 0 {
		return nil
	}
	var out []api.Evidence
	for i, x := range rows {
		if x.day < window[0].day || !x.calendar || x.spreadBP <= r.SpreadBP {
			continue
		}
		reverted := false
		for _, y := range rows[i+1 : min(len(rows), i+1+r.RevertDays)] {
			reverted = reverted || y.spreadBP <= r.SpreadBP
		}
		out = append(out, api.Evidence{Rule: "calendar_seasonal", Series: api.SpreadName, Day: x.day,
			Value: num(x.spreadBP), Threshold: num(r.SpreadBP), Fired: reverted, Note: strings.Join(x.labels, ",")})
	}
	return out
}
