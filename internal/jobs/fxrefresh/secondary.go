package fxrefresh

import (
	"context"
	"strconv"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/fxpairs"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/sources"
)

var _ AttachSecondaryFunc = AttachSecondary

// AttachSecondary attaches the fill source to a job New built and reports true; any other job is left alone (false).
func AttachSecondary(j contracts.Job, second sources.Source) bool {
	jb, ok := j.(*job)
	if !ok {
		return false
	}
	jb.second = second
	return true
}

// fill asks the attached source, for every listed pair that has a FRED series, over [day - fill_lookback_days, day]
// and inserts each point with a positive value as source fred_h10. InsertFxRates leaves a stored key alone, so
// nothing is replaced. Every failure is logged and never reaches the result of Run. No source attached means no call.
func (j *job) fill(ctx context.Context, day contracts.Day) {
	if j.second == nil {
		return
	}
	d, err := time.Parse(dayLayout, string(day))
	if err != nil {
		return
	}
	from := contracts.Day(d.AddDate(0, 0, -j.m.FillLookbackDays).Format(dayLayout))
	for _, p := range j.pairs {
		if p.Base != "USD" {
			continue
		}
		series, ok := j.fredSeries(ctx, p)
		if ok {
			j.fillPair(ctx, p.Pair, series, from, day)
		}
	}
}

func (j *job) fillPair(ctx context.Context, pair, series string, from, day contracts.Day) {
	pts, err := j.second.Fetch(ctx, sources.FetchPlan{SeriesIDs: []string{series}, From: from, To: day})
	if err != nil {
		j.log.Warn("fx_refresh: fill source failed", "day", string(day), "error", err.Error())
		return
	}
	now := j.clk.Now().UTC()
	var rows []contracts.FxRate
	for _, p := range pts {
		if p.Value == nil || !(*p.Value > 0) {
			continue
		}
		rows = append(rows, contracts.FxRate{
			Pair: pair, Rate: strconv.FormatFloat(*p.Value, 'f', -1, 64),
			RateDay: types.SerializableDate{Time: p.ObservationDate.Time}, ReceivedAt: now, QuotedAt: now, Source: sourceFred,
		})
	}
	if len(rows) == 0 {
		return
	}
	if _, err := j.w.InsertFxRates(ctx, rows); err != nil {
		j.log.Warn("fx_refresh: fill insert failed", "day", string(day), "error", err.Error())
	}
}

// fredSeries is the sym_fred of the pair's instrument in master.instrument_identifier (units of the quote per USD). A
// pair with none, or a store that does not keep the table, is logged with the reason and not filled.
func (j *job) fredSeries(ctx context.Context, p fxpairs.Pair) (string, bool) {
	name := pairSpec(p).Name
	book, ok := j.w.(shared.SchemeBook)
	if !ok {
		j.log.Warn("fx_refresh: fill skipped", "pair", p.Pair, "reason", "no identifier for fx "+name+" at fred: the store does not keep the identifier table")
		return "", false
	}
	v, found, err := book.SchemeIdentifier(ctx, "fx", name, "sym_fred")
	if err != nil {
		j.log.Warn("fx_refresh: fill skipped", "pair", p.Pair, "reason", "identifier read failed", "error", err.Error())
		return "", false
	}
	if !found || v == "" {
		j.log.Warn("fx_refresh: fill skipped", "pair", p.Pair, "reason", "no identifier for fx "+name+" at fred (sym_fred)")
		return "", false
	}
	return v, true
}
