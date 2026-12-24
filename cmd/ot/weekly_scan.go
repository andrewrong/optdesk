package main

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner/sched"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
)

// Design: R-optdesk-89. Once a week the store is compared with every contract from its start day, and what is
// missing goes to the requests of the catch-up pass (catchup_contract.go) with the same backoff, not_backfillable
// record and cap. The datasets of the fill pass (fill_pass.go), with a contract here or not, are audited instead. The
// scan runs no job.

// scanLedger keeps the time of the last finished scan; the scheduler ledger of the database implements it.
type scanLedger interface {
	// LastScan is the time the last scan finished; the zero time when none has.
	LastScan(ctx context.Context) (time.Time, error)
	SetLastScan(ctx context.Context, at time.Time) error
}

// scanRun is one scan in progress: the datasets not yet finished. A round that is cut off at the request limit
// leaves its datasets here, and the next round continues with them.
type scanRun struct{ left []string }

// weeklyScan runs one round of the weekly scan: it starts a scan when a week has passed since the last finished
// one, or continues the one a cut-off round left, and records the finish once every dataset is done.
func (h *consoleHost) weeklyScan(ctx context.Context) error {
	return h.weeklyScanWithin(ctx, catchUpCap)
}

// weeklyScanWithin is weeklyScan with at most room requests, what the pass cap leaves after the catch-up.
func (h *consoleHost) weeklyScanWithin(ctx context.Context, room int) error {
	p := h.contractPassOf()
	if p == nil || p.scanLedger == nil || h.post == nil {
		return nil
	}
	run, err := h.scanToRun(ctx, p)
	if err != nil || run == nil {
		return err
	}
	left, sent, err := h.scanRound(ctx, p, run.left, room)
	run.left = left
	if h.log != nil {
		h.log.Info("weekly scan", "component", "ot", "dispatched", sent, "deferred", len(left))
	}
	if err != nil || len(left) > 0 {
		return err
	}
	if err := p.scanLedger.SetLastScan(ctx, h.clk.Now()); err != nil {
		return fmt.Errorf("record the weekly scan: %w", err)
	}
	h.mu.Lock()
	h.scan = nil
	h.mu.Unlock()
	return nil
}

// scanToRun gives the scan in progress, or a new one when it is due, or nil.
func (h *consoleHost) scanToRun(ctx context.Context, p *contractPass) (*scanRun, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.scan != nil {
		return h.scan, nil
	}
	last, err := p.scanLedger.LastScan(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the last weekly scan: %w", err)
	}
	loc, err := time.LoadLocation(marketZone)
	if err != nil {
		return nil, fmt.Errorf("zone %s: %w", marketZone, err)
	}
	if !sched.ScanDue(h.clk.Now(), last, p.scanWeekday, loc) {
		return nil, nil
	}
	left := p.datasets()
	for _, ds := range h.fill.audited() {
		if !slices.Contains(left, ds) {
			left = append(left, ds)
		}
	}
	h.scan = &scanRun{left: left}
	return h.scan, nil
}

// datasets are the datasets with a contract, once each, in the order of the contracts.
func (p *contractPass) datasets() []string {
	var out []string
	for _, c := range p.contracts {
		if !slices.Contains(out, c.Dataset) {
			out = append(out, c.Dataset)
		}
	}
	return out
}

// scanRound reads the gaps of the datasets with scanParallel workers, one worker per dataset, and requests them
// one dataset at a time up to the limit of the round. It returns the datasets that are not done: those cut at the
// limit, those that failed and those not reached after an error.
func (h *consoleHost) scanRound(ctx context.Context, p *contractPass, datasets []string, room int) ([]string, int, error) {
	today, err := dayOrDefault(h.clk, "")
	if err != nil {
		return datasets, 0, err
	}
	rows, err := h.post.Recent(ctx, catchUpRecent)
	if err != nil {
		return datasets, 0, err
	}
	budget := sched.ScanRoom(catchUpCap, catchUpCap-room, p.scanLimit)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		mu       sync.Mutex // guards budget, n, done and first
		n        catchUpCounts
		sent     int
		done     = map[string]bool{}
		first    error
		work     = make(chan string, len(datasets))
		workers  sync.WaitGroup
		perScan  = max(p.scanParallel, 1)
		finished = func(ds string, err error) {
			mu.Lock()
			defer mu.Unlock()
			if err != nil && first == nil {
				first = err
				cancel()
			}
			done[ds] = err == nil
		}
	)
	for _, ds := range datasets {
		work <- ds
	}
	close(work)
	for range min(perScan, len(datasets)) {
		workers.Go(func() {
			for ds := range work {
				if ctx.Err() != nil {
					return
				}
				// A dataset of the fill pass is audited within its progress instead of compared from the start day.
				if p := h.fillPassOf(); slices.Contains(p.audited(), ds) {
					finished(ds, h.auditFill(ctx, p, ds))
					continue
				}
				gaps, ok, err := h.contractGaps(ctx, p, ds, today)
				if err != nil || !ok {
					finished(ds, err)
					continue
				}
				mu.Lock()
				q, cut, err := h.requestGaps(ctx, p, ds, gaps, rows, today, budget, &n)
				budget -= q
				sent += q
				mu.Unlock()
				finished(ds, err)
				if cut {
					mu.Lock()
					done[ds] = false
					mu.Unlock()
				}
			}
		})
	}
	workers.Wait()
	left := slices.DeleteFunc(slices.Clone(datasets), func(ds string) bool { return done[ds] })
	return left, sent, first
}

// recaptureAccountToday asks for today's account snapshot after the gateway came back: account_capture runs once
// a day and is not run again after a disconnect. It enqueues one request when today's account.capture key is
// still missing and the due time of account_capture today has passed.
func (h *consoleHost) recaptureAccountToday(ctx context.Context) error {
	p := h.contractPassOf()
	if p == nil || h.post == nil || !p.hasContract(accountDataset) {
		return nil
	}
	today, err := dayOrDefault(h.clk, "")
	if err != nil {
		return err
	}
	if due, err := accountCaptureDue(h.clk.Now(), today); err != nil || !due {
		return err
	}
	gaps, ok, err := h.contractGaps(ctx, p, accountDataset, today)
	if err != nil || !ok {
		return err
	}
	if !slices.ContainsFunc(gaps, func(g completeness.Gap) bool {
		return g.Requestable() && g.Key.Day == completeness.ObservationDay(today)
	}) {
		return nil
	}
	if _, err := (ctxPoster{h.post}).Enqueue(ctx, jobrequest.Request{JobID: accountCaptureJob, Day: string(today)}); err != nil {
		return fmt.Errorf("request %s: %w", accountCaptureJob, err)
	}
	return nil
}

const (
	accountDataset    = "account.capture"
	accountCaptureJob = "account_capture"
)

// accountCaptureDue says whether the due time of account_capture on day has passed at now.
func accountCaptureDue(now time.Time, day contracts.Day) (bool, error) {
	zone, dueAt := marketZone, ""
	for _, j := range dataHealthJobs() {
		if j.ID == accountCaptureJob {
			dueAt = j.DueAt
			if j.Zone != "" {
				zone = j.Zone
			}
		}
	}
	if dueAt == "" {
		return false, nil
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return false, fmt.Errorf("zone of %s: %w", accountCaptureJob, err)
	}
	t, err := time.ParseInLocation("2006-01-02 15:04", string(day)+" "+dueAt, loc)
	if err != nil {
		return false, fmt.Errorf("due time of %s: %w", accountCaptureJob, err)
	}
	return !now.Before(t), nil
}
