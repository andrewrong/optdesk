package main

import (
	"fmt"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
)

// Design: R-optdesk-186. One mechanism for the jobs that run once per market: the declaration below names the
// markets of a job, each with its calendar, zone, offset and the local start time of a normal session day; the
// wiring builds one job instance per market from one code path, and the job console and the data health page list
// the instances from the same declaration. Which market a subject belongs to is the job's own reading of
// instrumentclass, never a branch on a market name in the wiring.

// marketDecl is one market of a job.
type marketDecl struct {
	// suffix of the job id: empty for the first market of the job (it keeps the job id, so history and gaps stay
	// attached), "_jp" for the Tokyo instance.
	suffix   string
	calendar string
	zone     string
	// offset of the slot from the anchor of the job.
	offset time.Duration
	// due is true for a job whose start the pages show as a due time; the time is derived from the offset (slot).
	due bool
}

// normalClose is the local close "HHMM" of a normal session day of each market calendar. The start of a job that
// follows the close is this plus its offset: the pages derive their due time from the offset the scheduler gets.
var normalClose = map[string]string{instrumentclass.CalendarUS: "1600", instrumentclass.CalendarJP: "1530"}

// slot is the start of a normal session day as "HHMM" local time of zone: the close plus the offset, the very offset
// the instance hands to the scheduler. Empty for a job that shows no due time or a calendar with no normal close.
func (d marketDecl) slot() string {
	c, err := time.Parse("1504", normalClose[d.calendar])
	if !d.due || err != nil {
		return ""
	}
	return c.Add(d.offset).Format("1504")
}

// marketJobs are the jobs that run once per market, by base id. The first market of a job takes the subjects whose
// calendar no market has. Account-level jobs (account_capture, option_ledger, statement_capture) are not here.
var marketJobs = map[string][]marketDecl{
	"bars_refresh": {
		{"", instrumentclass.CalendarUS, "America/New_York", 10 * time.Minute, true},
		{"_jp", instrumentclass.CalendarJP, "Asia/Tokyo", 10 * time.Minute, true},
	},
	"recon_bars": {
		{"", instrumentclass.CalendarUS, "America/New_York", 30 * time.Minute, true},
		{"_jp", instrumentclass.CalendarJP, "Asia/Tokyo", 30 * time.Minute, true},
	},
	// iv_history collects the day's IBKR implied volatility 10 minutes after the close of its market, so the Tokyo
	// instance (Japanese stocks and N225) runs after the Tokyo close and never takes today's value earlier.
	"iv_history": {
		{"", instrumentclass.CalendarUS, "America/New_York", 10 * time.Minute, true},
		{"_jp", instrumentclass.CalendarJP, "Asia/Tokyo", 10 * time.Minute, true},
	},
	"underlying_resolve": {
		{"", instrumentclass.CalendarUS, "America/New_York", 45 * time.Minute, true},
		{"_jp", instrumentclass.CalendarJP, "Asia/Tokyo", 45 * time.Minute, true},
	},
	// The event jobs run 30 minutes after the close of their market and fetch only the source and the names of it. They
	// carry no due time on the pages (an empty slot): a present-only day is open for repair from its own date.
	"earnings_refresh": {
		{"", instrumentclass.CalendarUS, "America/New_York", 30 * time.Minute, false},
		{"_jp", instrumentclass.CalendarJP, "Asia/Tokyo", 30 * time.Minute, false},
	},
	"dividend_capture": {
		{"", instrumentclass.CalendarUS, "America/New_York", 30 * time.Minute, false},
		{"_jp", instrumentclass.CalendarJP, "Asia/Tokyo", 30 * time.Minute, false},
	},
	// The compute and check jobs follow the close of their market: compute_figures 20 minutes after it, position_marks 40,
	// book_risk 45 (one whole-book result, rewritten after each market's close) and data_check 120. Only compute_figures
	// shows a due time on the pages, the first market's slot as before.
	"compute_figures": {
		{"", instrumentclass.CalendarUS, "America/New_York", 20 * time.Minute, true},
		{"_jp", instrumentclass.CalendarJP, "Asia/Tokyo", 20 * time.Minute, true},
	},
	"position_marks": {
		{"", instrumentclass.CalendarUS, "America/New_York", 40 * time.Minute, true},
		{"_jp", instrumentclass.CalendarJP, "Asia/Tokyo", 40 * time.Minute, true},
	},
	"book_risk": {
		{"", instrumentclass.CalendarUS, "America/New_York", 45 * time.Minute, false},
		{"_jp", instrumentclass.CalendarJP, "Asia/Tokyo", 45 * time.Minute, false},
	},
	"data_check": {
		{"", instrumentclass.CalendarUS, "America/New_York", 120 * time.Minute, false},
		{"_jp", instrumentclass.CalendarJP, "Asia/Tokyo", 120 * time.Minute, false},
	},
}

// marketAfter are the upstream jobs of an instance, by instance id, that the job's own declaration (JobRules.After
// of the job without a market) does not give: the jobs of its own market that it reads. An instance with no entry
// takes the declaration of its job. The account job runs after the US close only, so the Tokyo position_marks
// follows none, and the Tokyo book_risk and data_check name the Tokyo jobs.
var marketAfter = map[string][]string{
	"compute_figures":    {"iv_history", "option_eod", "quote_snapshot"},
	"compute_figures_jp": {"iv_history_jp", "option_eod_jp"},
	"position_marks":     {"account_capture"},
	"book_risk_jp":       {"option_candidates_jp", "position_marks_jp"},
	"data_check_jp":      {"book_risk_jp", "recon_bars_jp"},
}

// fxCalendars are the market calendars the exchange rate follows: one rate per day any of them has a session (the
// dataset obs.fx_rate is shared by the markets, so fx_refresh and fx_intraday are one job each). Adding a market is
// a line here.
var fxCalendars = []string{instrumentclass.CalendarUS, instrumentclass.CalendarJP}

// fxCalendarID is the calendar id of the fx jobs: the union of fxCalendars.
func fxCalendarID() string { return shared.UnionCalendarID(fxCalendars) }

// marketsOf is the instances of the job base: nil when the job has one instance only.
func marketsOf(base string) []shared.Market {
	decls := marketJobs[base]
	cals := make([]string, 0, len(decls))
	for _, d := range decls {
		cals = append(cals, d.calendar)
	}
	out := make([]shared.Market, 0, len(decls))
	for i, d := range decls {
		out = append(out, shared.Market{ID: base + d.suffix, Calendar: d.calendar, Zone: d.zone, Offset: d.offset,
			Calendars: cals, After: slices.Clone(marketAfter[base+d.suffix]), Rest: i == 0})
	}
	return out
}

// marketOfInstance is the market of the instance id of the job base; false when id is no instance of base.
func marketOfInstance(base, id string) (shared.Market, bool) {
	for _, m := range marketsOf(base) {
		if m.ID == id {
			return m, true
		}
	}
	return shared.Market{}, false
}

// marketIDsOf is the ids of the instances of base, the base id first; just base for a job with one instance.
func marketIDsOf(base string) []string {
	ms := marketsOf(base)
	if len(ms) == 0 {
		return []string{base}
	}
	ids := make([]string, 0, len(ms))
	for _, m := range ms {
		ids = append(ids, m.ID)
	}
	return ids
}

// marketOfID returns the declaration of the instance id and the base id it belongs to.
func marketOfID(id string) (d marketDecl, base string, ok bool) {
	for b, decls := range marketJobs {
		for _, d := range decls {
			if b+d.suffix == id {
				return d, b, true
			}
		}
	}
	return marketDecl{}, "", false
}

// baseIDOf is the base id of the job instance id: id itself for a job that has one instance.
func baseIDOf(id string) string {
	if _, base, ok := marketOfID(id); ok {
		return base
	}
	return id
}

// withMarketRows inserts, after each row of a job that has more markets, the row of every other instance: same row,
// the instance id and, for a row that has a zone, the zone of its market.
func withMarketRows(rows []jobRow) []jobRow {
	out := make([]jobRow, 0, len(rows)+len(marketJobs))
	for _, r := range rows {
		out = append(out, r)
		for _, d := range marketJobs[r.ID] {
			if d.suffix == "" {
				continue
			}
			c := r
			c.ID = r.ID + d.suffix
			if r.Zone != "" {
				c.Zone = d.zone
			}
			out = append(out, c)
		}
	}
	return out
}

// withMarketManifests adds to m the entry of every instance of a job that runs once per market: the datasets of the
// base job on the calendar of the instance. A base id with no entry gets none.
func withMarketManifests(m map[string]dataHealthManifest) map[string]dataHealthManifest {
	for base, decls := range marketJobs {
		b, ok := m[base]
		if !ok {
			continue
		}
		for _, d := range decls {
			if d.suffix == "" {
				continue
			}
			m[base+d.suffix] = dataHealthManifest{calendar: d.calendar, datasets: slices.Clone(b.datasets), slot: d.slot()}
		}
	}
	return m
}

// withMarketSlots adds to m the start time of every instance of a job that runs once per market, and the time of the
// first market's instance, both from the declaration: the "HHMM" local time of its zone.
func withMarketSlots(m map[string]dataHealthTimeSlot) map[string]dataHealthTimeSlot {
	for base, decls := range marketJobs {
		for _, d := range decls {
			m[base+d.suffix] = dataHealthTimeSlot{slot: d.slot(), zone: d.zone}
		}
	}
	return m
}

// marketFunc makes a job built by its constructor the instance of one market (barsrefresh.WithMarket and its
// siblings).
type marketFunc func(contracts.Job, shared.Market) (contracts.Job, error)

// forMarket applies with to j. A nil with, or a market without an id (a factory built for no market), leaves j as built.
func forMarket(with marketFunc, j contracts.Job, m shared.Market) (contracts.Job, error) {
	if with == nil || m.ID == "" {
		return j, nil
	}
	out, err := with(j, m)
	if err != nil {
		return nil, fmt.Errorf("build %s job failed: %w", m.ID, err)
	}
	return out, nil
}

// isExtraMarket reports whether id is the instance of a market other than the first of its job. A coverage cell is per
// dataset, not per market, so the cell-based repair and catch-up leave such an instance out: the first instance
// asks for the cell, and the contract pass asks each instance for the gaps of its own market.
func isExtraMarket(id string) bool {
	d, _, ok := marketOfID(id)
	return ok && d.suffix != ""
}

// withMarketReasons gives every instance of a job that runs once per market the reason of its base job.
func withMarketReasons(m map[string]string) map[string]string {
	for base, decls := range marketJobs {
		reason, ok := m[base]
		if !ok {
			continue
		}
		for _, d := range decls {
			if d.suffix != "" {
				m[base+d.suffix] = reason
			}
		}
	}
	return m
}
