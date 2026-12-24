package main

import (
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/data_health_page"
)

// Design: R-optdesk-390. Every dataset a job writes is in exactly one class, which says whether a gap of a past day
// can still be filled.

// dataClass is how the data of a past day can be had.
type dataClass int

const (
	// classBackfill: the source serves history, so a gap of any day can be filled.
	classBackfill dataClass = iota + 1
	// classLive: the data exists only at the time (option chains, quotes, marks); a past day is lost.
	classLive
	// classLatest: only the newest state matters (event dates, lists, plans); a past day is not worth fetching.
	classLatest
	// classDerived: computed from stored data, so only the recent days are computed again.
	classDerived
)

// dataKey is one dataset a job writes; job is the base id, so the market instances of a job share the class.
type dataKey struct{ job, dataset string }

// dataClasses is the class of every (job, dataset) of jobTable; a job added without one fails
// TestEveryDatasetHasOneClass.
var dataClasses = map[dataKey]dataClass{
	// The sources serve history.
	{"bars_refresh", "obs.price_bar"}:   classBackfill,
	{"fx_refresh", "obs.fx_rate"}:       classBackfill,
	{"fred_series", "obs.series_point"}: classBackfill,
	{"iv_history", "readings.reading"}:  classBackfill, // the run reads the history bars up to the asked day
	// The statement of a day is out a day later and can still be read then.
	{"statement_capture", "account.capture"}: classBackfill,
	// fundamentals reads the whole SEC document of each name and keeps the facts up to the day.
	{"fundamentals", "obs.fundamental_fact"}: classBackfill,
	// master_filings saves every filing not saved yet, however old.
	{"master_filings", "masters.filing"}: classBackfill,
	// The Flex query of option_ledger returns a period of trades, not only the day.
	{"option_ledger", "optionledger.flex_trade_row"}: classBackfill,

	// The broker gives only the present.
	{"account_capture", "account.capture"}:       classLive,
	{"position_marks", "account.position_mark"}:  classLive,
	{"option_eod", "obs.option_eod"}:             classLive,
	{"option_eod_jp", "obs.option_eod_jp"}:       classLive,
	{"option_eod_index", "obs.option_eod_index"}: classLive,
	{"quote_snapshot", "obs.quote_snapshot"}:     classLive,
	{"option_open", "obs.option_open"}:           classLive,
	{"option_open_jp", "obs.option_open.jp"}:     classLive,
	{"spot_refresh_us", "obs.spot_price"}:        classLive,
	{"spot_refresh_jp", "obs.spot_price"}:        classLive,
	{"fx_intraday", "obs.fx_rate"}:               classLive,

	// Only the newest state is used.
	{"earnings_refresh", "obs.earnings_date"}:            classLatest,
	{"dividend_capture", "obs.dividend_expectation"}:     classLatest,
	{"calendar_refresh", "master.session_day"}:           classLatest,
	{"calendar_hours_us", "master.session_hours_notice"}: classLatest,
	{"calendar_hours_jp", "master.session_hours_notice"}: classLatest,
	// macro_events replaces the future events as of the run day, so a past day would put back an old view.
	{"macro_events", "obs.macro_event"}:                       classLatest,
	{"underlying_resolve", "settings.underlying"}:             classLatest,
	{"option_list_preopen", "master.option_list"}:             classLatest,
	{"option_list_zone", "master.option_list"}:                classLatest,
	{"option_list_preopen_jp", "master.option_list.jp"}:       classLatest,
	{"option_open_resolve", "master.option_contract"}:         classLatest,
	{"option_open_resolve_jp", "master.option_contract.jp"}:   classLatest,
	{"option_open_resolve_gap", "master.option_contract.gap"}: classLatest,
	{"option_open_plan", "plan.option_open_item"}:             classLatest,
	{"option_open_plan_jp", "plan.option_open_item.jp"}:       classLatest,

	// Computed from stored data.
	{"compute_figures", "readings.reading"}:                 classDerived,
	{"option_candidates", "candidates.option_candidate"}:    classDerived,
	{"option_candidates_jp", "candidates.option_candidate"}: classDerived,
	{"book_risk", "strategy.result"}:                        classDerived,
	{"recon_bars", "recon.run"}:                             classDerived,
	{"data_check", "datacheck.run"}:                         classDerived,
}

// classOf is the class of the dataset as the job writes it; 0 when the table has none.
func classOf(job, dataset string) dataClass { return dataClasses[dataKey{baseIDOf(job), dataset}] }

// finalDataset reports whether no job that writes the dataset can fill a past day of it: every writer is live or
// latest. A dataset the table does not have is not final.
func finalDataset(dataset string) bool {
	found := false
	for k, c := range dataClasses {
		if k.dataset != dataset {
			continue
		}
		if c != classLive && c != classLatest {
			return false
		}
		found = true
	}
	return found
}

// derivedDays is how many of the newest trading days the automatic catch-up computes again.
const derivedDays = 3

// jobDay is the date of now in the zone of the job; today for a job without a usable zone.
func jobDay(job *data_health_page.Job, now time.Time, today contracts.Day) contracts.Day {
	if job.Zone == "" {
		return today
	}
	loc, err := time.LoadLocation(job.Zone)
	if err != nil {
		return today
	}
	return contracts.Day(now.In(loc).Format(dayLayout))
}

// dropByClass removes the gap cells the automatic catch-up must not ask for: every day but day (today of the job) for
// live and latest data, and the days before the newest derivedDays trading days for derived data. The cells are one
// per trading day, oldest first.
func dropByClass(cells []data_health_page.Cell, class dataClass, day contracts.Day, n *catchUpCounts) []data_health_page.Cell {
	var keep func(contracts.Day) bool
	switch class {
	case classLive, classLatest:
		keep = func(d contracts.Day) bool { return d == day }
	case classDerived:
		if len(cells) <= derivedDays {
			return cells
		}
		first := cells[len(cells)-derivedDays].Day
		keep = func(d contracts.Day) bool { return d >= first }
	case classBackfill:
		return cells
	default: // a dataset without a class is left as it was
		return cells
	}
	gaps := gapSet(cells)
	return slices.DeleteFunc(slices.Clone(cells), func(c data_health_page.Cell) bool {
		if !gaps[c.Day] || keep(c.Day) {
			return false
		}
		n.skippedClass++
		return true
	})
}
