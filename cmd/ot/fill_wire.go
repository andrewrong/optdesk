package main

import (
	"context"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/fillprogress"
	"github.com/andrewrong/optdesk/internal/store/fillprogresspg"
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
	host.setFillPass(newFillPass(progress, src, cal, fillSets(cs, ids)))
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
