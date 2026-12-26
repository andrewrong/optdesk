package main

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/data_health_page"
	"github.com/andrewrong/optdesk/internal/store/coverage"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
)

// Design: R-optdesk-178. A history hang of a gateway ends with its history farm up again (a farm_broken that goes
// up, or a new up-since of the farm). The gap days of the history jobs are then requested at once: the catch-up
// backoff and the "already requested today" rule were made for a broker that stays broken, not for one that is back.

// historyFarm is the data farm the pyside history probe reports on.
const historyFarm = "ushmds"

// historyJobs are the base ids of the jobs that read history bars from the gateway; the market instances of a base
// (bars_refresh_jp, iv_history_jp) are history jobs too.
var historyJobs = []string{"bars_refresh", "fx_refresh", "iv_history"}

// recoverHistoryGaps requests the gap days of bars_refresh, fx_refresh and iv_history without looking at earlier
// requests of the same (job, day). A request that is still open stays the one request (Enqueue answers Existing).
// It stops at catchUpCap requests; the ordinary catch-up pass continues what is left.
func (h *consoleHost) recoverHistoryGaps(ctx context.Context) error {
	// The items the outage left open are due already: the pass of the ledger asks for them now.
	l := h.workOf()
	if l != nil {
		l.wakeAt(h.clk.Now())
	}
	// By the ledger alone, what an outage left is an item: no history is filled beside it.
	if l.byDue() {
		return nil
	}
	if h.post == nil || h.cov == nil {
		return nil
	}
	ctx, cancel := clockTimeout(ctx, h.clk, catchUpTimeout)
	defer cancel()
	today, err := dayOrDefault(h.clk, "")
	if err != nil {
		return err
	}
	now := h.clk.Now().UTC()
	cp := h.contractPassOf()
	cov := newPassCoverage(h.cov)
	requested := 0
	for _, j := range dataHealthJobs() {
		if l.owns(j.ID) || !slices.Contains(historyJobs, baseIDOf(j.ID)) {
			continue
		}
		for _, ds := range j.Datasets {
			if requested >= catchUpCap {
				return nil
			}
			var q int
			if cp.hasContract(ds) {
				q, err = h.requestContractDays(ctx, cp, ds, &j, today, catchUpCap-requested)
			} else {
				q, err = h.requestCellDays(ctx, cov, ds, &j, now, today, catchUpCap-requested)
			}
			requested += q
			if err != nil {
				return err
			}
		}
	}
	if h.log != nil {
		h.log.Info("history recovery backfill", "component", "ot", "requested", requested)
	}
	return nil
}

func (h *consoleHost) requestContractDays(ctx context.Context, cp *contractPass, ds string, job *data_health_page.Job,
	today contracts.Day, limit int) (int, error) {
	gaps, ok, err := h.contractGaps(ctx, cp, ds, today)
	if err != nil || !ok {
		return 0, err
	}
	rows, err := h.post.Recent(ctx, catchUpRecent)
	if err != nil {
		return 0, fmt.Errorf("read requests: %w", err)
	}
	now := h.clk.Now().UTC()
	jobGaps := cp.gapsOfCalendar(ds, job.Calendar, gaps)
	queued := 0
	for _, day := range gapDaysOf(job, jobGaps, cp.presentOnly(ds), today) {
		if queued >= limit {
			break
		}
		if cp.unchangedGap(rows, job.ID, day, gapKeysOf(jobGaps, day), now) {
			continue
		}
		res, err := ctxPoster{h.post}.Enqueue(ctx, jobrequest.Request{JobID: job.ID, Day: day, Subjects: gapKeysOf(jobGaps, day)})
		if err != nil {
			return queued, err
		}
		switch res.Outcome {
		case jobrequest.EnqueueCreated:
			queued++
		case jobrequest.EnqueueExisting, jobrequest.EnqueueWithdrawing:
		case jobrequest.EnqueueBusy:
			return queued, errRepairUnavailable
		default:
			return queued, errRepairUnavailable
		}
	}
	return queued, nil
}

func (h *consoleHost) requestCellDays(ctx context.Context, cov coverage.Reader, ds string, job *data_health_page.Job,
	now time.Time, today contracts.Day, limit int) (int, error) {
	cells, err := repairCells(ctx, cov, job, ds, now, today)
	if err != nil {
		return 0, fmt.Errorf("read the cells of %s: %w", ds, err)
	}
	// A coverage cell is per dataset: ask the job only for a day where a key it plans is open, as catch-up does.
	// iv_history is a window-ending job but shares readings.reading with other jobs, so it is checked too.
	if owner := h.ownerOf(job.ID); owner != nil {
		cells = h.dropNotOwned(ctx, cells, owner)
	}
	if slices.Contains(windowEndingJobs, job.ID) {
		var n catchUpCounts
		cells = newestGapOnly(cells, &n)
	}
	q, _, err := repairGapsFor(ctx, cells, job, ctxPoster{h.post}, limit, h.openSubjectsOf(job.ID))
	return q, err
}

// historyWatch finds, from the readings of a gateway pass, a history farm that is back. It keeps what it saw of
// each gateway: whether the state was farm_broken and the up-since of the history farm. The first reading of a
// gateway only records; a farm_broken that turns up, or a new up-since, is a recovery.
type historyWatch struct {
	broken map[string]bool
	since  map[string]time.Time
}

// back updates the watch with the readings and reports whether some gateway's history came back.
func (w *historyWatch) back(rs []gatewayReading) bool {
	if w.broken == nil {
		w.broken, w.since = map[string]bool{}, map[string]time.Time{}
	}
	back := false
	for _, r := range rs {
		if !r.answered {
			continue
		}
		_, seen := w.since[r.alias]
		switch r.health.State {
		case "farm_broken":
			w.broken[r.alias] = true
		case "up":
			back = back || w.broken[r.alias]
			w.broken[r.alias] = false
		}
		since := historySince(r.health.Farms)
		back = back || (seen && !since.IsZero() && r.health.State == "up" && !since.Equal(w.since[r.alias]))
		w.since[r.alias] = since
	}
	return back
}

func historySince(farms []broker.Farm) time.Time {
	for _, f := range farms {
		if f.Name == historyFarm && f.Up {
			return f.Since
		}
	}
	return time.Time{}
}
