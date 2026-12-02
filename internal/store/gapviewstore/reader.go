// Package gapviewstore implements gapview.Reader over the observation store and dataset contracts.
package gapviewstore

import (
	"context"
	"fmt"

	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/gapview"
	"github.com/andrewrong/optdesk/internal/store/observation"
)

var _ gapview.Reader = Reader{}

// Reader reads gapview.Results from the observation store under dataset contracts.
type Reader struct {
	Contracts []completeness.Contract
	Store     observation.Store
}

// Dataset returns the Result of dataset over [from, to]. ok is false when no contract declares the dataset: the
// page then has no store answer for it.
func (r Reader) Dataset(ctx context.Context, dataset string, from, to completeness.ObservationDay) (res gapview.Result, ok bool, err error) {
	for _, c := range r.Contracts {
		if c.Dataset != dataset {
			continue
		}
		part, err := r.read(ctx, c, from, to)
		if err != nil {
			return gapview.Result{}, true, err
		}
		// Several contracts may share a dataset (a daily, a weekly and a monthly set of series): the answer is the union.
		res.From, res.To = part.From, part.To
		res.Expected = append(res.Expected, part.Expected...)
		res.Gaps = append(res.Gaps, part.Gaps...)
		res.DataDate = max(res.DataDate, part.DataDate)
		ok = true
	}
	return res, ok, nil
}

func (r Reader) read(ctx context.Context, c completeness.Contract, from, to completeness.ObservationDay) (gapview.Result, error) {
	stored, err := r.Store.View(ctx, c.Dataset, "", from, to)
	if err != nil {
		return gapview.Result{}, fmt.Errorf("read %s: %w", c.Dataset, err)
	}
	res := gapview.Result{From: from, To: to}
	for _, k := range completeness.ExpectedKeys(c, to) {
		if k.Day >= from {
			res.Expected = append(res.Expected, k)
		}
	}
	for _, g := range completeness.Gaps(c, to, stored) {
		if g.Key.Day >= from {
			res.Gaps = append(res.Gaps, g)
		}
	}
	valid := c.Valid
	if valid == nil {
		valid = completeness.DefaultValid
	}
	var values []completeness.ValidValue
	for _, s := range stored {
		if valid(s) {
			values = append(values, completeness.ValidValue{Key: s.Key, Source: s.Source, Value: s.Value})
		}
	}
	res.DataDate = completeness.DataDate(values)
	return res, nil
}
