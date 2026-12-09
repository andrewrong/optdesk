package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/jobs/optioncandidates"
	"github.com/andrewrong/optdesk/internal/jobs/optionopen"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/candidatecur"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
)

// Design: R-optdesk-184. A manual re-capture of option data is a console request whose job id names the market
// (option_recapture, option_recapture_jp) and whose scope is one underlying symbol or empty for the whole market. The
// host runs the pull job of the market over the stored plan, then the candidate job of the market over the names that
// came back, under the same two job locks as the scheduled runs. Market differences are in this table and in the
// manifests of the jobs; nothing branches on a market name.

// reasonMarketClosed is the reason of a re-capture asked while the market is not in session.
const reasonMarketClosed = "market_closed"

// recaptureMarket is one market of the re-capture.
type recaptureMarket struct {
	jobID, pullJob, candJob string
	pullDataset             string
	calendar, zone          string
	currency                string
	lunch                   [2]time.Duration // offsets from local midnight; both zero without a lunch break
}

var recaptureMarkets = []recaptureMarket{
	{jobID: "option_recapture", pullJob: "option_open", candJob: "option_candidates", pullDataset: optionopen.PullDatasetID,
		calendar: instrumentclass.CalendarUS, zone: "America/New_York", currency: "USD"},
	{jobID: "option_recapture_jp", pullJob: "option_open_jp", candJob: "option_candidates_jp", pullDataset: optionopen.PullDatasetIDJP,
		calendar: instrumentclass.CalendarJP, zone: "Asia/Tokyo", currency: "JPY",
		lunch: [2]time.Duration{11*time.Hour + 30*time.Minute, 12*time.Hour + 30*time.Minute}},
}

// recaptureCandidateDataset is the dataset id shown on the candidate line of a re-capture request.
const recaptureCandidateDataset = "candidates.option_candidate"

func recaptureMarketOf(jobID string) (recaptureMarket, bool) {
	for _, m := range recaptureMarkets {
		if m.jobID == jobID {
			return m, true
		}
	}
	return recaptureMarket{}, false
}

// recaptureDeps are what the host needs besides its jobs: the calendar and the rows of the newest candidate run.
type recaptureDeps struct {
	cal  clock.Calendar
	prev func(ctx context.Context, m recaptureMarket, day contracts.Day) ([]store.Candidate, error)
}

// setRecapture gives the host what it needs to run re-capture requests; without it they are refused not_runnable.
func (h *consoleHost) setRecapture(d recaptureDeps) {
	h.mu.Lock()
	h.rc = &d
	h.mu.Unlock()
}

func (h *consoleHost) recaptureDeps() *recaptureDeps {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.rc
}

// lockIDsOf is the job locks a request takes: its own job, or the pull and candidate jobs of a re-capture.
func lockIDsOf(req jobrequest.Request) []string {
	if m, ok := recaptureMarketOf(req.JobID); ok {
		return []string{m.pullJob, m.candJob}
	}
	return []string{req.JobID}
}

// heldByAny is heldBy over several jobs: the first one that is locked.
func heldByAny(h runner.JobLockHolder, ids []string) (job string, since time.Time, busy bool) {
	for _, id := range ids {
		if since, busy := heldBy(h, id); busy {
			return id, since, true
		}
	}
	return "", time.Time{}, false
}

// marketOpenNow tells whether the market is in session at now by its calendar: a session day, between the open and the
// close, and outside the lunch break.
func (m recaptureMarket) openNow(ctx context.Context, cal clock.Calendar, day contracts.Day, now time.Time) (bool, error) {
	s, err := cal.Session(ctx, m.calendar, day)
	if err != nil {
		return false, fmt.Errorf("session of %s on %s: %w", m.calendar, day, err)
	}
	if !s.IsSession || now.Before(s.OpenAt) || !now.Before(s.CloseAt) {
		return false, nil
	}
	loc, err := time.LoadLocation(m.zone)
	if err != nil {
		return false, fmt.Errorf("zone %s: %w", m.zone, err)
	}
	local := now.In(loc)
	since := time.Duration(local.Hour())*time.Hour + time.Duration(local.Minute())*time.Minute + time.Duration(local.Second())*time.Second
	return m.lunch[1] <= m.lunch[0] || since < m.lunch[0] || since >= m.lunch[1], nil
}

// executeRecapture runs one re-capture request: it refuses before any broker call when the day is not today, the
// market is closed or the day has no plan; then it takes the locks of the pull and the candidate jobs, re-captures and
// recomputes. Its key lines are the pull and then the candidates.
func (h *consoleHost) executeRecapture(ctx context.Context, req jobrequest.Request, m recaptureMarket, jobs []contracts.Job) outcome {
	d := h.recaptureDeps()
	pull, _ := jobByID(jobs, m.pullJob).(optionopen.Recapturer)
	cands, _ := jobByID(jobs, m.candJob).(optioncandidates.Recomputer)
	if d == nil || pull == nil || cands == nil {
		return refused(reasonNotRunnable)
	}
	day, now := contracts.Day(req.Day), h.clk.Now()
	loc, err := time.LoadLocation(m.zone)
	if err != nil || now.In(loc).Format(time.DateOnly) != req.Day {
		return refused(reasonNotToday)
	}
	open, err := m.openNow(ctx, d.cal, day, now)
	if err != nil {
		h.logFailed(req, err)
		return outcome{state: jobrequest.StateFailed, reason: reasonError}
	}
	if !open {
		return refused(reasonMarketClosed)
	}
	keys, _, err := jobByID(jobs, m.pullJob).Plan(ctx, day)
	if err != nil {
		h.logFailed(req, err)
		return outcome{state: jobrequest.StateFailed, reason: reasonPlanFailed}
	}
	if len(keys) == 0 {
		return refused(reasonNoPlan)
	}
	unlock, ok := h.lockAll(lockIDsOf(req))
	if !ok {
		return refused(reasonJobRunning)
	}
	defer unlock()
	return h.recaptureRun(ctx, req, m, day, pull, cands, d)
}

func (h *consoleHost) recaptureRun(ctx context.Context, req jobrequest.Request, m recaptureMarket, day contracts.Day,
	pull optionopen.Recapturer, cands optioncandidates.Recomputer, d *recaptureDeps) outcome {
	subject := req.Scope
	if subject == "" {
		subject = "market"
	}
	res, fresh := pull.Recapture(ctx, day, req.Scope)
	out := outcome{state: jobrequest.StateDone, reason: reasonCompleted,
		lines: []jobrequest.KeyLine{recaptureLine(m.pullDataset, subject, res)}}
	if interrupted(ctx) {
		out.state, out.reason = jobrequest.StateInterrupted, reasonStopped
		return out
	}
	if res.Err != nil {
		h.logFailed(req, res.Err)
		out.state, out.reason = jobrequest.StateFailed, reasonError
	}
	if len(fresh) == 0 {
		if res.Err == nil {
			out.reason = reasonNoUsable
		}
		return out
	}
	prev := func(c context.Context, day contracts.Day) ([]store.Candidate, error) { return d.prev(c, m, day) }
	cres := cands.Recompute(ctx, day, fresh, prev)
	out.lines = append(out.lines, recaptureLine(recaptureCandidateDataset, subject, cres))
	if cres.Err != nil {
		h.logFailed(req, cres.Err)
		out.state, out.reason = jobrequest.StateFailed, reasonError
	}
	return out
}

// reasonNoUsable is the reason of a re-capture that brought no usable quote: nothing was recomputed.
const reasonNoUsable = "no_usable_quote"

func recaptureLine(dataset, subject string, res contracts.JobResult) jobrequest.KeyLine {
	l := jobrequest.KeyLine{Dataset: dataset, Subject: subject, Group: runner.GroupRan, Status: "ok", Returned: res.Returned, Usable: res.Usable}
	if res.Err != nil {
		l.Status, l.ErrorCode = "error", "error"
	}
	return l
}

func jobByID(jobs []contracts.Job, id string) contracts.Job {
	for _, j := range jobs {
		if j.ID() == id {
			return j
		}
	}
	return nil
}

// lockAll takes the locks of ids in order; one that is held releases the others. A host with no lock set takes none.
func (h *consoleHost) lockAll(ids []string) (unlock func(), ok bool) {
	h.mu.Lock()
	locks := h.locks
	h.mu.Unlock()
	if locks == nil {
		return func() {}, true
	}
	var undo []func()
	release := func() {
		for _, u := range slices.Backward(undo) {
			u()
		}
	}
	for _, id := range ids {
		u, got := locks.TryLock(id)
		if !got {
			release()
			return nil, false
		}
		undo = append(undo, u)
	}
	return release, true
}

func init() { register("recapture", recaptureCmd) }

// recaptureCmd posts a re-capture request: --market us|jp, --symbol for one underlying (the whole market without it).
func recaptureCmd(a *app, args []string) error {
	fs := flag.NewFlagSet("recapture", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	market := fs.String("market", "", "market to re-capture: us or jp")
	symbol := fs.String("symbol", "", "one underlying symbol; empty is the whole market")
	day := fs.String("day", "", "session day (default: today in the market zone)")
	var ef enqueueFlags
	ef.register(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	m, ok := map[string]int{"us": 0, "jp": 1}[*market]
	if !ok {
		return errors.New("recapture: --market is us or jp")
	}
	mk := recaptureMarkets[m]
	if *day == "" {
		loc, err := time.LoadLocation(mk.zone)
		if err != nil {
			return fmt.Errorf("recapture: zone %s: %w", mk.zone, err)
		}
		*day = a.deps.newClock().Now().In(loc).Format(time.DateOnly)
	}
	req := jobrequest.Request{JobID: mk.jobID, Day: *day, Scope: *symbol}
	return enqueue(context.Background(), a, "recapture", []jobrequest.Request{req}, ef)
}

// openRecapture gives the host the calendar and a reader of the newest candidate run, opened with the pages DSN. A
// build or profile without the reader leaves re-capture requests refused not_runnable, with one warn line. The func
// closes what it opened.
func openRecapture(ctx context.Context, a *app, host *consoleHost, cal clock.Calendar, pagesDSN string) func() {
	noop := func() {}
	if host == nil || cal == nil {
		return noop
	}
	if a.deps.openOldCandidate == nil || pagesDSN == "" {
		a.log.Warn("re-capture off: no candidate reader", "component", "ot", "status", "re-capture off")
		return noop
	}
	st, err := a.deps.openOldCandidate(ctx, pagesDSN)
	if err != nil {
		a.log.Warn("re-capture off: candidate reader open failed", "component", "ot", "status", "re-capture off")
		return noop
	}
	host.setRecapture(recaptureDeps{cal: cal, prev: newestRunReader(st)})
	return func() { _ = st.Close() }
}

// newestRunReader reads the rows of the newest run of the day in the currency of the market, of every kind. A store that
// reads by currency is asked for it; the plain reader holds the USD rows only.
func newestRunReader(st candidateStore) func(context.Context, recaptureMarket, contracts.Day) ([]store.Candidate, error) {
	return func(ctx context.Context, m recaptureMarket, day contracts.Day) ([]store.Candidate, error) {
		var out []store.Candidate
		for _, kind := range []string{"short_put", "covered_call", "held_call_guard"} {
			if cur, ok := st.(candidatecur.Reader); ok {
				rows, err := cur.CandidatesIn(ctx, day, kind, m.currency)
				if err != nil {
					return nil, err
				}
				for _, r := range rows {
					out = append(out, r.Candidate)
				}
				continue
			}
			if m.calendar != instrumentclass.CalendarUS {
				return nil, fmt.Errorf("the candidate store cannot be read in %s", m.currency)
			}
			rows, err := st.Candidates(ctx, day, kind)
			if err != nil {
				return nil, err
			}
			out = append(out, rows...)
		}
		return out, nil
	}
}
