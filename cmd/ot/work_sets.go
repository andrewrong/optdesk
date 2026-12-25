package main

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/presence"
)

// The sets of the work ledger: which subjects of which dataset each of its jobs keeps complete.

const (
	// dueLag is how long after a close the day of the session is due.
	dueLag = 3 * time.Hour
	// dayLookback bounds the walk to the last due session and to the next one, in calendar days.
	dayLookback = 16
	// ledgerEpoch is before any stored row.
	ledgerEpoch = contracts.Day("1900-01-01")
	// passCap is the most requests one pass makes; the rest follow catchUpEvery later.
	passCap = 40
)

// The most calendar days one request of a job reaches back: backfill_days of barsrefresh/job.toml and of
// ivhistory/job.toml, and fill_lookback_days of fxrefresh/job.toml. A longer run of days is cut into pieces of this
// size.
const (
	barsSpan = 400
	fxSpan   = 14
	ivSpan   = 400
)

// workSet is the subjects of one dataset on one session calendar.
type workSet struct {
	dataset  string
	calendar string
	subjects []string
	// job is the only job that is asked, and the set is left alone while it is not built.
	job string
	// contracts give the expected days of each subject; nil: every session of the calendar.
	contracts []completeness.Contract
	// published counts a day of a contract only once its maximum publish lag has passed.
	published bool
	// view is the name the stored days are read under; empty: dataset.
	view string
	// noValue is the name the days stored without a value are read under: the source answered them, so they are no
	// gap; empty: the dataset has none.
	noValue string
	// planned takes the subjects from the keys job plans now, not from a list fixed at the start.
	planned bool
	// start is the first day every subject is expected to have; empty: from the first day it is known by.
	start contracts.Day
	// history asks for a subject without any stored day from start with one item of its whole history, before it
	// gets an item for a day.
	history bool
	// refresh is the ledger dataset of the planned daily run of the job, which runs once a day also when the day has
	// a value already; empty: the job has none.
	refresh string
	// span is the most calendar days one request reaches back; 0: no limit.
	span int
}

// viewName is the name the stored days of the set are read under.
func (s workSet) viewName() string { return cmp.Or(s.view, s.dataset) }

// The ledger datasets of the planned daily runs, one item per subject and run day, and of the whole-history pulls of
// the bars: one item for a new stock, dated the start of the set, and one per split or restatement, dated by it.
const (
	seriesRefresh = "fred_series.refresh"
	fxRefresh     = "obs.fx_rate.refresh"
	barsHistory   = "obs.price_bar.history"
)

// The implied volatility of the work ledger: the keys of iv_history in the ledger dataset of all readings, and the name
// package presence reads their days under.
const (
	readingsDataset = "readings.reading"
	ivView          = "readings.iv_ibkr"
)

// ivSets are one set for each market instance of iv_history, over the stocks the instance plans.
func ivSets() []workSet {
	var out []workSet
	for _, m := range marketsOf(jobIvHistory) {
		out = append(out, workSet{dataset: readingsDataset, view: ivView, calendar: m.Calendar, job: m.ID, planned: true,
			noValue: presence.IvIbkrNoValue, span: ivSpan})
	}
	return out
}

// barSets are the sets of the daily bars, one for each market instance of bars_refresh, and of the daily rate. The
// days they expect start where the contracts of the datasets do.
func barSets(cs []completeness.Contract) []workSet {
	start := map[string]contracts.Day{}
	for _, c := range cs {
		start[c.Dataset] = contracts.Day(c.Expected.Start)
	}
	var out []workSet
	for _, m := range marketsOf("bars_refresh") {
		out = append(out, workSet{dataset: barsDataset, calendar: m.Calendar, job: m.ID, planned: true,
			start: start[barsDataset], history: true, span: barsSpan})
	}
	return append(out, workSet{dataset: fxDataset, calendar: fxCalendarID(), job: "fx_refresh", planned: true,
		start: start[fxDataset], refresh: fxRefresh, span: fxSpan})
}

// seriesSet is the set of the macro series that have a contract (the daily, weekly and monthly ones of fred_series).
// The others have no items: only the daily refresh fetches them.
func seriesSet(a *app) (workSet, bool) {
	cs, err := fredContracts()
	if err != nil || len(cs) == 0 {
		a.log.Warn("series not filled: contracts not built", "component", "ot", "status", "failed")
		return workSet{}, false
	}
	set := workSet{dataset: cs[0].Dataset, calendar: calUS, job: jobFredSeries, contracts: cs, published: true,
		noValue: presence.SeriesNoValue, refresh: seriesRefresh}
	for _, c := range cs {
		for _, s := range c.Expected.Subjects {
			set.subjects = append(set.subjects, s.ID)
		}
	}
	return set, true
}

// resolve gives set the subjects it has now. built is false when the set names a job the host does not have: nothing is
// asked for it then.
func (h *consoleHost) resolve(ctx context.Context, set workSet, today contracts.Day) (out workSet, built bool, err error) {
	jobs, _, _ := h.current()
	i := slices.IndexFunc(jobs, func(j contracts.Job) bool { return j.ID() == set.job })
	if i < 0 || !set.planned {
		return set, i >= 0, nil
	}
	keys, _, err := jobs[i].Plan(ctx, today)
	if err != nil {
		return set, false, fmt.Errorf("plan %s: %w", set.job, err)
	}
	set.subjects = nil
	for _, k := range keys {
		if k.DatasetID == set.dataset && !slices.Contains(set.subjects, k.SubjectKey) {
			set.subjects = append(set.subjects, k.SubjectKey)
		}
	}
	return set, true, nil
}

// force reports whether a want needs a forced run: the gaps of the store override the run ledger, which would skip a
// key it marks present also when its days are lost. A forced run re-runs the present keys the request names and no
// other, and it is asked only when a wanted key is marked.
func (h *consoleHost) force(ctx context.Context, w workWant) (bool, error) {
	present, err := h.ledger.Present(ctx, w.day)
	if err != nil {
		return false, fmt.Errorf("read the marks of %s: %w", w.day, err)
	}
	for _, subject := range w.subjects {
		if present[contracts.ExpectedKey{DatasetID: w.dataset, SubjectKey: subject}] == store.StatusPresent {
			return true, nil
		}
	}
	return false, nil
}

// earliest is the earlier of two times, a zero time counting as none.
func earliest(a, b time.Time) time.Time {
	if a.IsZero() || (!b.IsZero() && b.Before(a)) {
		return b
	}
	return a
}

func (h *consoleHost) workWarn(msg string, err error) {
	if h.log != nil {
		h.log.Warn(msg, "component", "ot", "class", errorClass(err), "err", causeText(err))
	}
}
