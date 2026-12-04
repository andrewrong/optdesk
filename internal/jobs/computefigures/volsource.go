package computefigures

import (
	"errors"
	"fmt"
	"strings"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/vol"
)

// seriesRead is the points of one series, the lines that feed the input hash and the source of its newest day
// ("" when the series was read from obs.series_point alone).
type seriesRead struct {
	series compute.Series
	lines  []string
	source vol.Source
}

// readSeries reads the series id between from and to. A series the vol reader knows is read per day from the
// preferred source and its lines carry the source of each day, so a switch of source changes the input hash;
// any other series, or no vol reader, reads obs.series_point.
func (r *runState) readSeries(id string, from, to contracts.Day) (seriesRead, error) {
	if r.j.stores.Vol != nil {
		pts, err := r.j.stores.Vol.VolPoints(r.ctx, id, from, to)
		if err == nil {
			return volRead(id, pts), nil
		}
		if !errors.Is(err, vol.ErrUnknownSeries) {
			return seriesRead{}, fmt.Errorf("computefigures: vol series %s: %w", id, err)
		}
	}
	pts, err := r.j.stores.Series.SeriesPoints(r.ctx, id, from, to)
	if err != nil {
		return seriesRead{}, fmt.Errorf("computefigures: series %s: %w", id, err)
	}
	s := r.j.ops.FromSeriesPoints(pts)
	out := seriesRead{series: s}
	for _, p := range s {
		out.lines = append(out.lines, id+"|"+string(p.Day)+"|"+fnum(p.Value))
	}
	return out, nil
}

func volRead(id string, pts []vol.Point) seriesRead {
	var out seriesRead
	for _, p := range pts {
		out.series = append(out.series, compute.Point{Day: p.Day, Value: p.Value})
		out.lines = append(out.lines, id+"|"+string(p.Day)+"|"+fnum(p.Value)+"|"+string(p.Source))
		out.source = p.Source
	}
	return out
}

// sourceTag is the source of the newest day of each series that came from the vol reader, joined by a comma in
// the order of the series; "" when none did.
func sourceTag(reads []seriesRead) string {
	var parts []string
	for _, s := range reads {
		if s.source != "" {
			parts = append(parts, string(s.source))
		}
	}
	return strings.Join(parts, ",")
}

// withSource adds the tag "source" to the parameters ps builds; an empty source adds none.
func withSource(ps paramsOf, source string) paramsOf {
	if source == "" {
		return ps
	}
	return func(f compute.Figure) []param {
		return append(ps(f), param{name: "source", tag: &source})
	}
}
