package shared

import (
	"context"
	"strconv"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/sources"
)

// SeriesSource presents a series adapter as the plan-based sources.Source a series job takes: one adapter
// request per series id over the plan's range, the rows mapped to series points. A series no adapter serves is
// left out of the answer; any other failure is the answer.
func SeriesSource(a sources.Adapter) sources.Source { return seriesSource{a} }

type seriesSource struct{ a sources.Adapter }

func (s seriesSource) Fetch(ctx context.Context, plan sources.FetchPlan) ([]contracts.SeriesPoint, error) {
	var out []contracts.SeriesPoint
	for _, id := range plan.SeriesIDs {
		rows, err := s.a.Fetch(ctx, sources.SeriesRequest{Kind: sources.KindSeries, Key: id, From: plan.From, To: plan.To})
		if err != nil {
			if isNotServed(err) {
				continue
			}
			return nil, err
		}
		for _, r := range rows {
			p, err := seriesPoint(r)
			if err != nil {
				return nil, err
			}
			out = append(out, p)
		}
	}
	return out, nil
}

// seriesPoint maps a row to the storage record of obs.series_point.
func seriesPoint(r sources.Row) (contracts.SeriesPoint, error) {
	day, err := time.Parse(dayLayout, string(r.Day))
	if err != nil {
		return contracts.SeriesPoint{}, newTypedErr(contracts.Permanent, "shared: %s has a bad row day", r.Source)
	}
	p := contracts.SeriesPoint{
		SeriesID: r.Key, ObservationDate: types.SerializableDate{Time: day}, Status: "no_value",
		Unit: contracts.SeriesUnit(r.Unit), Currency: r.Currency, Source: r.Source, PublishedAt: r.FetchedAt,
		SourceRevision: r.Revision, RealtimeStart: types.SerializableDate{Time: dayOr(r.RealtimeStart, day)},
		RealtimeEnd: types.SerializableDate{Time: dayOr(r.RealtimeEnd, day)},
	}
	if p.SourceRevision == "" {
		p.SourceRevision = string(r.Day)
	}
	text, ok := r.Values["value"]
	if r.Status != "ok" || !ok {
		return p, nil
	}
	v, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return contracts.SeriesPoint{}, newTypedErr(contracts.Permanent, "shared: %s has a bad value for %s", r.Source, r.Day)
	}
	p.Status, p.Value = "present", &v
	return p, nil
}

func dayOr(d contracts.Day, fallback time.Time) time.Time {
	if t, err := time.Parse(dayLayout, string(d)); err == nil {
		return t
	}
	return fallback
}
