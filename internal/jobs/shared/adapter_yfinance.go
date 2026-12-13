package shared

import (
	"context"
	"fmt"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/sources"
)

// YFinanceAdapter serves daily bars from a bar source.
type YFinanceAdapter struct {
	src sources.BarSource
	ids Identifiers
	clk clock.Clock
}

// NewYFinanceAdapter wraps src; ids holds the symbol and currency of each bar key.
func NewYFinanceAdapter(src sources.BarSource, ids Identifiers, clk clock.Clock) *YFinanceAdapter {
	return &YFinanceAdapter{src: src, ids: ids, clk: clk}
}

// Name is "yfinance".
func (*YFinanceAdapter) Name() string { return "yfinance" }

// Fetch asks the source for the whole range in one DailyBars call. A bar key with no identifier is not served.
func (a *YFinanceAdapter) Fetch(ctx context.Context, req sources.SeriesRequest) ([]sources.Row, error) {
	id, ok := a.ids.Lookup(req.Kind, req.Key)
	if req.Kind != sources.KindBar {
		return nil, sources.ErrNotServed
	}
	if !ok {
		return nil, noIdentifier(a.Name(), req.Kind, req.Key)
	}
	pair := sources.BarPair{Symbol: id.Symbol, Currency: id.Currency}
	res, err := a.src.DailyBars(ctx, sources.BarRequest{
		Pairs: []sources.BarPair{pair}, From: req.From, To: req.To, Adjusted: req.Adjusted, Actions: req.Actions,
	})
	if err != nil {
		return nil, asTypedErr(err, contracts.Retryable)
	}
	for _, u := range res.Unanswered {
		if u.Pair != pair {
			continue
		}
		if u.Code == sources.BarCodeNoData {
			return nil, nil
		}
		kind := contracts.Retryable
		if u.Code == sources.BarCodeSourceChanged || u.Code == sources.BarCodeCacheError {
			kind = contracts.Permanent
		}
		return nil, &codedErr{typedErr{kind: kind, err: fmt.Errorf("shared: yfinance did not answer %s: %s", req.Key, u.Code)}, u.Code}
	}
	now := a.clk.Now().UTC()
	var rows []sources.Row
	for _, b := range res.Bars {
		if b.Pair != pair || !inRange(b.Day, req.From, req.To) {
			continue
		}
		vals := map[string]string{"close": b.Close}
		for k, v := range map[string]string{"open": b.Open, "high": b.High, "low": b.Low, "volume": b.Volume, "adj_close": b.AdjClose} {
			if v != "" {
				vals[k] = v
			}
		}
		rows = append(rows, sources.Row{
			Kind: req.Kind, Key: req.Key, Day: b.Day, Values: vals, Status: "ok", Currency: id.Currency, Source: "yfinance", FetchedAt: now,
		})
	}
	return append(rows, actionRows(res, pair, req, now)...), nil
}

// actionRows maps the dividends and splits of the answer that lie in the range to rows with Values "action" and "value".
func actionRows(res sources.BarResult, pair sources.BarPair, req sources.SeriesRequest, now time.Time) []sources.Row {
	var rows []sources.Row
	for _, act := range res.Actions {
		if act.Pair != pair || !inRange(act.Day, req.From, req.To) {
			continue
		}
		rows = append(rows, sources.Row{
			Kind: req.Kind, Key: req.Key, Day: act.Day, Values: map[string]string{"action": act.Kind, "value": act.Value},
			Status: "ok", Source: "yfinance", FetchedAt: now,
		})
	}
	return rows
}
