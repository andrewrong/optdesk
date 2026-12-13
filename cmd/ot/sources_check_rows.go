package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// Design: docs/design/sources-check.md.

// rows returns the stored rows of the day and the rows the jobs fetched, by key, for the keys that were run.
func (c *checkCapture) rows(ctx context.Context, a checkArgs, keys []contracts.ExpectedKey) (stored, fetched map[string]checkRow, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	day := contracts.Day(a.day)
	switch a.dataset {
	case "price_bar":
		return c.priceRows(ctx, day)
	case "fx_rate":
		return c.fxRows(ctx, day, keys)
	}
	return c.seriesRows(ctx, day, keys)
}

func priceRow(p contracts.PriceBar) (string, checkRow) {
	vol := "-"
	if p.Volume != nil {
		vol = *p.Volume
	}
	tol := priceTol(p.Currency)
	return fmt.Sprintf("instrument=%d basis=%s", p.InstrumentID, p.Basis), checkRow{
		Source: string(p.Source),
		Fields: []checkField{{"open", p.Open, tol}, {"high", p.High, tol}, {"low", p.Low, tol}, {"close", p.Close, tol}, {"volume", vol, 0}},
	}
}

func (c *checkCapture) priceRows(ctx context.Context, day contracts.Day) (stored, fetched map[string]checkRow, err error) {
	fetched = map[string]checkRow{}
	for _, p := range c.prices {
		if p.SessionDay.Format(dayLayout) != string(day) {
			continue
		}
		k, r := priceRow(p)
		r.Key = k
		fetched[k] = r
	}
	stored = map[string]checkRow{}
	if c.bars == nil {
		return stored, fetched, errors.New("the bar store is not open")
	}
	for id := range c.ids {
		for _, basis := range []string{"trades", "adjusted_last"} {
			rows, err := c.bars.PriceBars(ctx, id, basis, day, day)
			if err != nil {
				return nil, nil, fmt.Errorf("price_bar instrument %d: %w", id, err)
			}
			newest := map[string]contracts.PriceBar{}
			for _, p := range rows {
				k, _ := priceRow(p)
				if p.SessionDay.Format(dayLayout) == string(day) && p.AdjustEpoch >= newest[k].AdjustEpoch {
					newest[k] = p
				}
			}
			for _, p := range newest {
				k, r := priceRow(p)
				r.Key = k
				stored[k] = r
			}
		}
	}
	return stored, fetched, nil
}

func fxRow(f contracts.FxRate) (string, checkRow) {
	return "pair=" + f.Pair, checkRow{Source: string(f.Source), Fields: []checkField{{"rate", f.Rate, fxTol}}}
}

func (c *checkCapture) fxRows(ctx context.Context, day contracts.Day, keys []contracts.ExpectedKey) (stored, fetched map[string]checkRow, err error) {
	pairs := map[string]bool{}
	for _, k := range keys {
		pairs[k.SubjectKey] = true
	}
	fetched = map[string]checkRow{}
	for _, f := range c.fx {
		if f.RateDay.Format(dayLayout) != string(day) || !pairs[f.Pair] {
			continue
		}
		k, r := fxRow(f)
		r.Key = k
		fetched[k] = r
	}
	stored = map[string]checkRow{}
	if c.bars == nil {
		return stored, fetched, errors.New("the bar store is not open")
	}
	for pair := range pairs {
		rows, err := c.bars.FxRates(ctx, pair, day, day)
		if err != nil {
			return nil, nil, fmt.Errorf("fx_rate %s: %w", pair, err)
		}
		for _, f := range rows {
			if f.RateDay.Format(dayLayout) != string(day) {
				continue
			}
			k, r := fxRow(f)
			r.Key = k
			stored[k] = r
		}
	}
	return stored, fetched, nil
}

func seriesRow(p contracts.SeriesPoint) (string, checkRow) {
	value := "-"
	if p.Value != nil {
		value = strconv.FormatFloat(*p.Value, 'f', -1, 64)
	}
	// Tol -1: half a unit of the last published digit, found from the two values (sameValue).
	return "series=" + p.SeriesID, checkRow{Source: p.Source, Fields: []checkField{{"status", p.Status, 0}, {"value", value, -1}}}
}

func (c *checkCapture) seriesRows(ctx context.Context, day contracts.Day, keys []contracts.ExpectedKey) (stored, fetched map[string]checkRow, err error) {
	ids := map[string]bool{}
	for _, k := range keys {
		ids[k.SubjectKey] = true
	}
	fetched = map[string]checkRow{}
	for _, p := range c.points {
		if p.ObservationDate.Format(dayLayout) != string(day) || !ids[p.SeriesID] {
			continue
		}
		k, r := seriesRow(p)
		r.Key = k
		fetched[k] = r
	}
	stored = map[string]checkRow{}
	if c.series == nil {
		return stored, fetched, errors.New("the series store is not open")
	}
	for id := range ids {
		rows, err := c.series.SeriesPoints(ctx, id, day, day)
		if err != nil {
			return nil, nil, fmt.Errorf("series_point %s: %w", id, err)
		}
		newest := map[string]contracts.SeriesPoint{}
		for _, p := range rows {
			k, _ := seriesRow(p)
			if cur, ok := newest[k]; p.ObservationDate.Format(dayLayout) == string(day) &&
				(!ok || p.RealtimeStart.Format(dayLayout) >= cur.RealtimeStart.Format(dayLayout)) {
				newest[k] = p
			}
		}
		for _, p := range newest {
			k, r := seriesRow(p)
			r.Key = k
			stored[k] = r
		}
	}
	return stored, fetched, nil
}
