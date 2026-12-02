package fredseries

import (
	"context"
	"strconv"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/sources"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/observation"
)

// NewWithObservations builds the job like NewWithSecondary and, when obs is not nil, makes it write every point it
// fetched as a raw observation and size its fetch windows by the gaps in obs: a series is fetched from its oldest gap,
// not from the run day only (docs/design/data-completeness.md, Decisions 3 and 9).
func NewWithObservations(src, second sources.Source, obs observation.Store, w store.SeriesWriter, clk clock.Clock) (contracts.Job, error) {
	cj, err := NewWithSecondary(src, second, w, clk)
	if err != nil {
		return nil, err
	}
	j, _ := cj.(*job)
	j.obs = obs
	return j, nil
}

// oldestGaps is, per series, the oldest requestable gap day not after day; a series without one is not in the map.
func (j *job) oldestGaps(ctx context.Context, day contracts.Day) map[string]contracts.Day {
	if j.obs == nil {
		return nil
	}
	asOf := completeness.ObservationDay(day)
	out := map[string]contracts.Day{}
	for _, c := range j.m.contracts() {
		stored, err := j.obs.View(ctx, c.Dataset, "", c.Expected.Start, asOf)
		if err != nil {
			j.log.Warn("fred_series: gaps not read, window not widened", "day", string(day), "error", err.Error())
			continue
		}
		for _, g := range completeness.Gaps(c, asOf, stored) {
			if _, seen := out[g.Key.Subject]; !seen && g.Requestable() {
				out[g.Key.Subject] = contracts.Day(g.Key.Day)
			}
		}
	}
	return out
}

// widen is from, or the oldest gap day of ids when that is earlier: the series is asked for the periods it lacks.
func widen(from contracts.Day, ids []string, gaps map[string]contracts.Day) contracts.Day {
	for _, id := range ids {
		if g, ok := gaps[id]; ok && g < from {
			from = g
		}
	}
	return from
}

// record writes the points of one fetch as raw observations and, for each expected key of the fetched range that
// has no valued point, a source_absent row whose evidence is the range the source answered. It judges nothing: the
// gap is the store's. A fetch that returned no point at all gives no absent row (an empty answer proves nothing).
// A failed write is logged; the next catch-up sees the gap and asks again.
func (j *job) record(ctx context.Context, g fetchGroup, to contracts.Day, points []contracts.SeriesPoint) {
	if j.obs == nil || len(points) == 0 {
		return
	}
	now := j.clk.Now()
	contracted := map[string]completeness.Contract{}
	for _, c := range j.m.contracts() {
		for _, s := range c.Expected.Subjects {
			contracted[s.ID] = c
		}
	}
	have := map[completeness.Key]bool{}
	var rows []completeness.Stored
	for _, p := range points {
		if _, ok := contracted[p.SeriesID]; !ok || p.Value == nil {
			continue
		}
		k := completeness.Key{Dataset: seriesDatasetID, Subject: p.SeriesID, Day: completeness.ObservationDay(p.ObservationDate.Format(dayLayout))}
		have[k] = true
		src := fredSource
		if p.Source != "" {
			src = completeness.Source(p.Source)
		}
		rows = append(rows, completeness.Stored{Key: k, Source: src, FetchedAt: now, Status: completeness.StatusOK,
			Value: strconv.FormatFloat(*p.Value, 'g', -1, 64)})
	}
	ev := &completeness.Evidence{Source: fredSource, From: completeness.ObservationDay(g.from), To: completeness.ObservationDay(to)}
	for _, id := range g.ids {
		c, ok := contracted[id]
		if !ok {
			continue
		}
		one := c
		one.Expected.Subjects = []completeness.Subject{{ID: id}}
		for _, k := range completeness.ExpectedKeys(one, ev.To) {
			if k.Day < ev.From || have[k] {
				continue
			}
			rows = append(rows, completeness.Stored{Key: k, Source: fredSource, FetchedAt: now, Status: completeness.StatusSourceAbsent, Evidence: ev})
		}
	}
	if err := j.obs.WriteRaw(ctx, rows); err != nil {
		j.log.Warn("fred_series: raw observations not written", "day", string(to), "error", err.Error())
	}
}
