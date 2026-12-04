package shared

import (
	"context"
	"strconv"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/sources"
)

// FREDAdapter serves series and FX H.10 keys from a FRED source.
type FREDAdapter struct {
	src sources.Source
	clk clock.Clock
}

// NewFREDAdapter wraps src; the key of a request is the FRED series id. A nil clk leaves FetchedAt zero for a
// point the source gave no publication instant.
func NewFREDAdapter(src sources.Source, clk clock.Clock) *FREDAdapter {
	return &FREDAdapter{src: src, clk: clk}
}

// Name is "fred".
func (*FREDAdapter) Name() string { return "fred" }

// Fetch fetches the range in one call to the source.
func (a *FREDAdapter) Fetch(ctx context.Context, req sources.SeriesRequest) ([]sources.Row, error) {
	pts, err := a.src.Fetch(ctx, sources.FetchPlan{SeriesIDs: []string{req.Key}, From: req.From, To: req.To})
	if err != nil {
		return nil, asTypedErr(err, contracts.Retryable)
	}
	rows := make([]sources.Row, 0, len(pts))
	for _, p := range pts {
		row := sources.Row{
			Kind: req.Kind, Key: p.SeriesID, Day: contracts.Day(p.ObservationDate.Format(dayLayout)), Status: "no_value",
			Unit: string(p.Unit), Currency: p.Currency, Revision: p.SourceRevision,
			RealtimeStart: contracts.Day(p.RealtimeStart.Format(dayLayout)), RealtimeEnd: contracts.Day(p.RealtimeEnd.Format(dayLayout)),
			Source: p.Source, FetchedAt: p.PublishedAt,
		}
		if row.FetchedAt.IsZero() && a.clk != nil {
			row.FetchedAt = a.clk.Now().UTC()
		}
		if p.Value != nil && p.Status != "no_value" {
			row.Status = "ok"
			row.Values = map[string]string{"value": strconv.FormatFloat(*p.Value, 'f', -1, 64)}
		}
		rows = append(rows, row)
	}
	return rows, nil
}
