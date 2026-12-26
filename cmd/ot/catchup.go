package main

import (
	"context"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/data_health_page"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
)

// Design: docs/design/auto-catch-up.md#4 (Decisions 1, 3, 4 and 7). The class of the data (data_class.go) says which
// days the pass may ask for.

// The trial limits of the catch-up pass (Decision 3 and 4).
const (
	// catchUpEvery is the least gap between two passes.
	catchUpEvery = 30 * time.Minute
	// catchUpCap is the most requests one pass enqueues.
	catchUpCap = 40
	// catchUpTimeout bounds one pass.
	catchUpTimeout = 2 * time.Minute
	// catchUpRecent is how many requests the pass reads to find the ones of today.
	catchUpRecent = 1000
)

// windowEndingJobs are the four jobs whose one run fetches a window ending at the day (bars_refresh, fx_refresh,
// fred_series and iv_history), so one request for the newest gap day also fetches the older ones (Decisions 5 and 8).
var windowEndingJobs = []string{"bars_refresh", "fx_refresh", "fred_series", "iv_history"}

// catchUpCounts is what one pass did.
type catchUpCounts struct {
	requested, skippedToday, skippedWindow, skippedNotDue, skippedRepeated, skippedClass int
}

// ctxPoster stops the posts of a pass whose context has ended, so the timeout holds between two requests.
type ctxPoster struct{ jobrequest.Poster }

func (p ctxPoster) Enqueue(ctx context.Context, r jobrequest.Request) (jobrequest.Enqueued, error) {
	if err := ctx.Err(); err != nil {
		return jobrequest.Enqueued{}, err
	}
	return p.Poster.Enqueue(ctx, r)
}

// catchUpDue says whether a pass is due now and, when it is, marks it started. A host without the poster or the
// coverage reader never is.
func (h *consoleHost) catchUpDue() bool {
	if h.post == nil || h.cov == nil {
		return false
	}
	now := h.clk.Now()
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.lastPass.IsZero() && now.Sub(h.lastPass) < catchUpEvery {
		return false
	}
	h.lastPass = now
	return true
}

// catchUpPass queues the repairable gap days of every dataset as ordinary requests: the days the owner's repair
// would queue, minus those its data class rules out (data_class.go), minus those of a day the job
// has not started yet (catchup_due.go), minus those of a (job, day)
// already requested on today's New York day, minus those that stayed a gap after requests on several days (until the
// wait of catchup_due.go has passed), and, for a job that fetches a window ending at the day, all but the newest. It
// enqueues at most catchUpCap requests, runs under catchUpTimeout and runs no job. A pass that stops early is
// continued by the next one. The datasets with a contract (catchup_contract.go) keep their own gaps and backoff: the
// start-time and several-days filters do not apply to them. What the work ledger asks for (work_pass.go) is left out.
func (h *consoleHost) catchUpPass(ctx context.Context) {
	ctx, cancel := clockTimeout(ctx, h.clk, catchUpTimeout)
	defer cancel()
	n, err := h.catchUp(ctx)
	if serr := h.weeklyScanWithin(ctx, catchUpCap-n.requested); serr != nil && h.log != nil {
		h.log.Warn("weekly scan stopped", "component", "ot", "class", errorClass(serr), "err", causeText(serr))
	}
	if h.log == nil {
		return
	}
	if err != nil {
		h.log.Warn("catch-up stopped", "component", "ot", "requested", n.requested)
		return
	}
	h.log.Info("catch-up", "component", "ot", "requested", n.requested, "skipped_today", n.skippedToday, "skipped_window", n.skippedWindow,
		"skipped_not_due", n.skippedNotDue, "skipped_repeated", n.skippedRepeated,
		"skipped_class", n.skippedClass)
}

func (h *consoleHost) catchUp(ctx context.Context) (n catchUpCounts, err error) {
	today, err := dayOrDefault(h.clk, "")
	if err != nil {
		return n, err
	}
	rows, err := h.post.Recent(ctx, catchUpRecent)
	if err != nil {
		return n, err
	}
	now := h.clk.Now().UTC()
	taken, repeated, err := pastRequests(rows, today, now)
	if err != nil {
		return n, err
	}
	st := ctxPoster{h.post}
	cov := newPassCoverage(h.cov)
	cp := h.contractPassOf()
	seen := h.askedElsewhere()
	for _, j := range dataHealthJobs() {
		for _, ds := range j.Datasets {
			if seen[ds] {
				continue
			}
			seen[ds] = true
			if cp.hasContract(ds) {
				q, err := h.catchUpContract(ctx, cp, ds, rows, today, catchUpCap-n.requested, &n)
				n.requested += q
				if err != nil {
					return n, err
				}
				continue
			}
			jobs := repairJobsOf(ds)
			for i := range jobs {
				owner, asked := h.catchUpOwner(jobs[i].ID)
				if !asked {
					continue
				}
				left := catchUpCap - n.requested
				if left <= 0 {
					return n, nil
				}
				cells, err := repairCells(ctx, cov, &jobs[i], ds, now, today)
				if err != nil {
					return n, err
				}
				// before the other rules: a day the class of the data rules out is no gap to request.
				cells = dropByClass(cells, classOf(jobs[i].ID, ds), jobDay(&jobs[i], now, today), &n)
				// before the window rule: a day not started yet must not hide the older ones.
				cells = h.dropNotDue(ctx, cells, jobs[i].ID, today, &n)
				// also before it: a day waiting out repeatedWait must not hide the older ones for that long.
				cells = dropRepeated(cells, jobs[i].ID, repeated, &n)
				// newest first: a newest day already requested today lets no older day through.
				if slices.Contains(windowEndingJobs, jobs[i].ID) {
					cells = newestGapOnly(cells, &n)
				}
				cells = dropTaken(cells, jobs[i].ID, taken, &n)
				if owner != nil {
					cells = h.dropNotOwned(ctx, cells, owner)
				}
				q, _, err := repairGapsFor(ctx, cells, &jobs[i], st, left, h.openSubjectsOf(jobs[i].ID))
				n.requested += q
				if err != nil {
					return n, err
				}
			}
		}
	}
	return n, nil
}

// askedElsewhere are the datasets the cell pass leaves out: those the work ledger finds every gap of (work_pass.go),
// and the series, which only fred_series writes.
func (h *consoleHost) askedElsewhere() map[string]bool {
	seen := map[string]bool{}
	if l := h.workOf(); l != nil {
		seen["obs.series_point"] = true
		for _, ds := range []string{barsDataset, fxDataset} {
			seen[ds] = l.keeps(ds)
		}
		for _, ds := range l.scheduledDatasets() {
			seen[ds] = true
		}
		for _, s := range l.daySets() {
			seen[s.viewDataset()], seen[s.dataset] = true, true
		}
	}
	return seen
}

// catchUpOwner is the reader of the keys of a job, nil for a job whose days are not split by key, and whether the
// cell pass asks the job at all: not one of the work ledger. A coverage cell is per dataset, not per market. An instance
// of another market than the first is asked only when the host can read its keys, so that it queues its own gaps and
// not a repeat of the first instance's.
func (h *consoleHost) catchUpOwner(id string) (owner *keyOwner, asked bool) {
	if !slices.Contains(windowEndingJobs, baseIDOf(id)) {
		owner = h.ownerOf(id)
	}
	return owner, !h.workOf().owns(id) && (!isExtraMarket(id) || owner != nil)
}

// pastRequests reads from the recent requests the (job, day) pairs the pass leaves out: those requested today and
// those waiting out repeatedWait.
func pastRequests(rows []jobrequest.Row, today contracts.Day, now time.Time) (taken, repeated map[string]bool, err error) {
	loc, err := time.LoadLocation(marketZone)
	if err != nil {
		return nil, nil, err
	}
	return requestedOn(rows, loc, today), repeatedDays(rows, loc, now), nil
}

// requestedOn is the set of (job, day) with a request, in any state, made on the New York day today.
func requestedOn(rows []jobrequest.Row, loc *time.Location, today contracts.Day) map[string]bool {
	taken := map[string]bool{}
	for _, r := range rows {
		if contracts.Day(r.RequestedAt.In(loc).Format(dayLayout)) == today {
			taken[r.Request.JobID+"|"+r.Request.Day] = true
		}
	}
	return taken
}

// dropTaken removes the gap cells of a (job, day) already requested today.
func dropTaken(cells []data_health_page.Cell, job string, taken map[string]bool, n *catchUpCounts) []data_health_page.Cell {
	gaps := gapSet(cells)
	out := cells[:0:0]
	for _, c := range cells {
		if gaps[c.Day] && taken[job+"|"+string(c.Day)] {
			n.skippedToday++
			continue
		}
		out = append(out, c)
	}
	return out
}

// newestGapOnly removes every gap cell but the newest one.
func newestGapOnly(cells []data_health_page.Cell, n *catchUpCounts) []data_health_page.Cell {
	gaps := data_health_page.GapDays(cells)
	if len(gaps) < 2 {
		return cells
	}
	newest := gaps[len(gaps)-1]
	gs := gapSet(cells)
	out := cells[:0:0]
	for _, c := range cells {
		if gs[c.Day] && c.Day != newest {
			n.skippedWindow++
			continue
		}
		out = append(out, c)
	}
	return out
}

func gapSet(cells []data_health_page.Cell) map[contracts.Day]bool {
	m := map[contracts.Day]bool{}
	for _, d := range data_health_page.GapDays(cells) {
		m[d] = true
	}
	return m
}
