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
	// slot is the start of a normal session day as "HHMM" local time of zone, the one the pages show.
	slot string
}

// marketJobs are the jobs that run once per market, by base id. The first market of a job takes the subjects whose
// calendar no market has. Account-level jobs (account_capture, option_ledger, statement_capture) and iv_history, which
// handles US names only, are not here.
var marketJobs = map[string][]marketDecl{
	"bars_refresh": {
		{"", instrumentclass.CalendarUS, "America/New_York", 10 * time.Minute, "1610"},
		{"_jp", instrumentclass.CalendarJP, "Asia/Tokyo", 10 * time.Minute, "1540"},
	},
	"recon_bars": {
		{"", instrumentclass.CalendarUS, "America/New_York", 30 * time.Minute, "1630"},
		{"_jp", instrumentclass.CalendarJP, "Asia/Tokyo", 30 * time.Minute, "1600"},
	},
	"underlying_resolve": {
		{"", instrumentclass.CalendarUS, "America/New_York", 45 * time.Minute, "1645"},
		{"_jp", instrumentclass.CalendarJP, "Asia/Tokyo", 45 * time.Minute, "1615"},
	},
}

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
			Calendars: cals, Rest: i == 0})
	}
	return out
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
			m[base+d.suffix] = dataHealthManifest{calendar: d.calendar, datasets: slices.Clone(b.datasets), slot: b.slot}
		}
	}
	return m
}

// withMarketSlots adds to m the start time of every instance of a job that runs once per market, and the time of the
// first market's instance, both from the declaration: the "HHMM" local time of its zone.
func withMarketSlots(m map[string]dataHealthTimeSlot) map[string]dataHealthTimeSlot {
	for base, decls := range marketJobs {
		for _, d := range decls {
			m[base+d.suffix] = dataHealthTimeSlot{slot: d.slot, zone: d.zone}
		}
	}
	return m
}

// marketFunc makes a job built by its constructor the instance of one market (barsrefresh.WithMarket and its
// siblings).
type marketFunc func(contracts.Job, shared.Market) (contracts.Job, error)

// forMarket applies with to j. A nil with leaves j as built, for a test that fakes the constructor.
func forMarket(with marketFunc, j contracts.Job, m shared.Market) (contracts.Job, error) {
	if with == nil {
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
