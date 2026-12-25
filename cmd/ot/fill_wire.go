package main

import (
	"context"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/fillprogress"
	"github.com/andrewrong/optdesk/internal/store/fillprogresspg"
	"github.com/andrewrong/optdesk/internal/store/presence"
)

// Design: R-optdesk-388: the production wiring of the fill pass (fill_pass.go).

// extFillPass is the key of the deps of the fill pass in extDeps.
const extFillPass = "fillpass"

// fillPassDeps are the stores the fill pass opens with the runner line.
type fillPassDeps struct {
	openProgress func(ctx context.Context, dsn string) (fillprogress.Store, error)
	openSource   func(ctx context.Context, a *app, dsn string) (observationSource, func())
}

func init() {
	extDeps[extFillPass] = func() any {
		return fillPassDeps{openProgress: fillprogresspg.Open, openSource: startGapSource}
	}
}

// startFillPass turns on the fill pass of the console host over the subjects of the bars and rate contracts; the
// returned func releases its stores. Without a host, a source, the contracts or the progress store the datasets stay
// on the catch-up pass, which is logged.
func startFillPass(ctx context.Context, a *app, host *consoleHost, cal clock.Calendar, dsn string) func() {
	d, ok := a.deps.ext[extFillPass].(fillPassDeps)
	if !ok || host == nil || cal == nil {
		return func() {}
	}
	src, closeSource := d.openSource(ctx, a, dsn)
	if src == nil {
		return closeSource
	}
	cs, ids, err := catchUpContractCalendars(ctx, a.log, cal, pageWatch(a))
	if err != nil {
		a.log.Warn("fill pass not started: contracts not built", "component", "ot", "status", "failed", "err", causeText(err))
		return closeSource
	}
	progress, err := d.openProgress(ctx, dsn)
	if err != nil {
		a.log.Warn("fill pass not started: progress store not opened", "component", "ot", "status", "failed", "err", causeText(err))
		return closeSource
	}
	sets := fillSets(cs, ids)
	if series, ok := seriesFillSet(a); ok {
		sets = append(sets, series)
	}
	host.setFillPass(newFillPass(progress, src, cal, append(sets, ivFillSets()...)))
	return func() {
		_ = progress.Close()
		closeSource()
	}
}

// fillSets are the sets of the datasets the pass fills, from their contracts and the calendar id of each.
func fillSets(cs []completeness.Contract, calendars []string) []fillSet {
	p := contractPass{calendars: calendars}
	var out []fillSet
	for i, c := range cs {
		if _, ok := fillSpan[c.Dataset]; !ok {
			continue
		}
		set := fillSet{dataset: c.Dataset, calendar: p.calendarOf(i), from: contracts.Day(c.Expected.Start)}
		for _, s := range c.Expected.Subjects {
			set.subjects = append(set.subjects, s.ID)
		}
		out = append(out, set)
	}
	return out
}

// seriesFillSet is the set of the macro series that have a contract (the daily, weekly and monthly ones of
// fred_series). The others keep no progress: the daily run of fred_series refetches them, and the catch-up pass does
// not ask that job at all.
func seriesFillSet(a *app) (fillSet, bool) {
	cs, err := fredContracts()
	if err != nil || len(cs) == 0 {
		a.log.Warn("series not filled: contracts not built", "component", "ot", "status", "failed")
		return fillSet{}, false
	}
	set := fillSet{dataset: cs[0].Dataset, calendar: calUS, from: contracts.Day(cs[0].Expected.Start),
		job: jobFredSeries, contracts: cs, published: true,
		checkMarks: true, noValue: presence.SeriesNoValue, paced: true}
	for _, c := range cs {
		for _, s := range c.Expected.Subjects {
			set.subjects = append(set.subjects, s.ID)
		}
	}
	return set, true
}

// The implied volatility of the fill pass: the keys of iv_history in the ledger dataset of all readings, and the name
// package presence reads their days under.
const (
	readingsDataset = "readings.reading"
	ivView          = "readings.iv_ibkr"
)

// ivFillSets are one set for each market instance of iv_history, over the stocks the instance plans.
func ivFillSets() []fillSet {
	var out []fillSet
	for _, m := range marketsOf(jobIvHistory) {
		out = append(out, fillSet{dataset: readingsDataset, view: ivView, calendar: m.Calendar, job: m.ID, planned: true,
			noValue: presence.IvIbkrNoValue, checkMarks: true})
	}
	return out
}
