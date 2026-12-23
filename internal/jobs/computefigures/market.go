package computefigures

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/store"
)

// marketScope is what makes a job the instance of one market: the market, whether it also computes the market-wide
// series (those of the US: FRED, the volatility indices, the technicals of the US indices), and its upstream ids.
type marketScope struct {
	m          shared.Market
	marketWide bool
	after      []string
}

// WithMarket makes j, a job built by New, NewWithEase or NewWithValuation (with or without the tech step), the
// instance of one market: it runs under m.ID on the calendar and offset of m, plans and stores only the underlyings
// and the valuation entries m takes, and the market-wide series only when m takes the rest (the first market). It
// returns j, or a copy of it for a job of another shape.
func WithMarket(j contracts.Job, m shared.Market) (contracts.Job, error) {
	if m.ID == "" || m.Calendar == "" {
		return nil, errors.New("computefigures: a market needs an id and a calendar")
	}
	switch v := j.(type) {
	case *job:
		return v.forMarket(m), nil
	case *valuationJob:
		cp := *v
		cp.job = v.forMarket(m)
		cp.deps.Entries = slices.DeleteFunc(slices.Clone(v.deps.Entries), func(e jobs.WatchEntry) bool {
			return !m.Takes(instrumentclass.CalendarOfMarket(instrumentclass.Market(e.Market)))
		})
		return &cp, nil
	}
	return nil, fmt.Errorf("computefigures: %T is not a compute_figures job", j)
}

// forMarket is a copy of j that is the instance of m.
func (j *job) forMarket(m shared.Market) *job {
	c := *j
	c.m.ID = m.ID
	c.sched.calendar, c.sched.offset = m.Calendar, m.Offset
	// The state of one instance is its own: the scan of old readings and the dirty days of the RV20.
	c.rv, c.legacy, c.recovered = &rvDirty{}, &legacyScan{}, &recoveredKeys{}
	c.scope = &marketScope{m: m, marketWide: m.Rest, after: slices.Clone(m.After)}
	c.stores.Catalog = marketCatalog{inner: j.stores.Catalog, inst: j.stores.Instruments, m: m}
	return &c
}

// marketWideKey is true for the key of a figure that belongs to no market: the series of FRED and the volatility
// indices, the technicals of the US indices and the ease.
func (j *job) marketWideKey(name, kind, subj string) bool {
	switch {
	case kind == kindMarket:
		return true
	case j.isRv20Key(name, kind, subj), j.isIvRv20Key(name, kind, subj):
		return true
	}
	return false
}

// takesMarketWide is false for an instance of a market that does not take the rest.
func (j *job) takesMarketWide() bool { return j.scope == nil || j.scope.marketWide }

// marketCatalog is the catalog of option_eod of one market: only the underlyings whose instrument m takes.
type marketCatalog struct {
	inner store.OptionEodCatalog
	inst  store.InstrumentReader
	m     shared.Market
}

func (c marketCatalog) OptionEodLatest(ctx context.Context, since contracts.Day) ([]store.OptionEodLatest, error) {
	all, err := c.inner.OptionEodLatest(ctx, since)
	if err != nil || len(all) == 0 {
		return all, err
	}
	cals := map[int64]string{}
	if c.inst != nil {
		ids := make([]int64, 0, len(all))
		for _, l := range all {
			ids = append(ids, l.UnderlyingID)
		}
		got, err := c.inst.Instruments(ctx, ids)
		if err != nil {
			return nil, fmt.Errorf("computefigures: instruments: %w", err)
		}
		for _, in := range got {
			cals[in.ID] = calendarOf(in.Spec)
		}
	}
	out := make([]store.OptionEodLatest, 0, len(all))
	for _, l := range all {
		if c.m.Takes(cals[l.UnderlyingID]) {
			out = append(out, l)
		}
	}
	return out, nil
}

// calendarOf is the calendar instrumentclass gives an instrument; "" when it cannot place it in a market.
func calendarOf(s store.InstrumentSpec) string {
	c, err := instrumentclass.Classify(instrumentclass.Input{Kind: s.Type, Currency: s.Currency, Exchange: s.MIC})
	if err != nil {
		return ""
	}
	return c.Calendar
}
