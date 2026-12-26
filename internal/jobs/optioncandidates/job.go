// Package optioncandidates is the option_candidates job: once per XNYS session day, five minutes after the
// open and after option_open, it evaluates the stored put chain of each watched US stock and writes one candidate row per contract
// (docs/design/option-candidates.md Decisions 1, 4, 5, 9, 13 and 15). It holds no dividend reader and no sender.
package optioncandidates

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/candidatecur"
)

//go:embed job.toml
var manifestBytes []byte

const datasetID = "candidates.option_candidate"

var _ NewOptionCandidatesJobFunc = New

type job struct {
	m       manifest
	slot    slot
	params  compute.CandidateParams
	scope   string // the owner-settings scope of the job, "short_put.us" or "short_put.jp"
	st      CandidateStores
	rule    compute.OptionCandidates
	entries []jobs.WatchEntry
	clk     clock.Clock
	guard   *onceGuard // nil: no once-per-day guard (recompute copies)

	mu      sync.Mutex
	skipped []string
}

type typedError struct {
	kind contracts.ErrorKind
	code string
	err  error
}

func (e *typedError) Error() string {
	if e.err == nil {
		return "optioncandidates: " + e.code
	}
	return "optioncandidates: " + e.code + ": " + e.err.Error()
}
func (e *typedError) Unwrap() error             { return e.err }
func (e *typedError) Kind() contracts.ErrorKind { return e.kind }

// fail is a failed run with a named code; a typed error of the store keeps its kind, any other is Retryable.
func fail(code string, err error) contracts.JobResult {
	kind := contracts.Retryable
	if te, ok := errors.AsType[contracts.TypedError](err); ok {
		kind = te.Kind()
	}
	return contracts.JobResult{Err: &typedError{kind: kind, code: code, err: err}}
}

// New builds the option_candidates job from the embedded job.toml. A nil Earnings, Accounts or Series reader
// gives unknown gates, never an error; the other readers, the writer, the rule and the clock are required.
func New(st CandidateStores, rule compute.OptionCandidates, entries []jobs.WatchEntry, clk clock.Clock) (contracts.Job, error) {
	if st.OptionEod == nil || st.Terms == nil || st.Names == nil || st.Catalog == nil || st.Candidates == nil ||
		st.SessionDays == nil || rule == nil || clk == nil {
		return nil, errors.New("optioncandidates: chain, terms, names, catalog, session day and candidate stores, the rule and the clock are required")
	}
	m, sl, params, err := parseManifest(manifestBytes)
	if err != nil {
		return nil, err
	}
	if err := checkSource(m.Source); err != nil {
		return nil, err
	}
	if err := checkCurrency(m.Source.Currency); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, e := range entries {
		if e.Issuer == "" {
			continue // skipped by name in split
		}
		if seen[e.Issuer] {
			return nil, errors.New("optioncandidates: an entry needs a unique issuer")
		}
		seen[e.Issuer] = true
	}
	if st.Strategy != nil {
		needs, err := needsOf(manifestBytes)
		if err != nil {
			return nil, err
		}
		if err := checkStrategyNeeds([]string{st.Strategy.ID()}, needs); err != nil {
			return nil, err
		}
	}
	return &job{m: m, slot: sl, params: params, scope: "short_put.us", st: st, rule: rule, entries: entries, clk: clk, guard: newOnceGuard()}, nil
}

// runParams is the manifest params with the owner's overrides of the job's scope. A missing reader or a read error
// keeps the manifest params; the error is logged and never fails the run.
func (j *job) runParams(ctx context.Context, at time.Time) compute.CandidateParams {
	p := j.params
	if j.st.Overrides == nil {
		return p
	}
	m, err := j.st.Overrides(ctx, at, j.scope)
	if err != nil {
		j.logger().Warn("owner settings not read, job.toml params used", "component", "jobs", "job", j.m.ID,
			"status", "degraded", "err", err)
		return p
	}
	q, err := applyOverrides(p, m)
	if err != nil {
		j.logger().Warn("owner settings refused, job.toml params used", "component", "jobs", "job", j.m.ID,
			"status", "degraded", "err", err)
		return p
	}
	return q
}

// applyOverrides sets the non-empty values of m over p; a text that is no integer or a window with min_dte above
// max_dte is an error, and the caller then keeps all of p.
func applyOverrides(p compute.CandidateParams, m map[string]string) (compute.CandidateParams, error) {
	for key, dst := range map[string]*int{"min_dte": &p.MinDTE, "max_dte": &p.MaxDTE} {
		if m[key] == "" {
			continue
		}
		n, err := strconv.Atoi(m[key])
		if err != nil {
			return p, fmt.Errorf("%s %q is not an integer", key, m[key])
		}
		*dst = n
	}
	if p.MinDTE > p.MaxDTE {
		return p, fmt.Errorf("min_dte %d is above max_dte %d", p.MinDTE, p.MaxDTE)
	}
	if v := m["max_spread"]; v != "" {
		p.MaxSpread = v
	}
	if v := m["put_delta_max"]; v != "" {
		p.PutDeltaMax = v
	}
	return p, nil
}

// ID is the job id of the manifest.
func (j *job) ID() string { return j.m.ID }

// Rules is the one declaration of the job's rules: the slot of the manifest, the run bound, the restart rule
// (false: a rerun is a new run id and adds rows), and the id of the job of the same day that option_candidates
// waits for: the open pull.
func (j *job) Rules() runner.JobRules { return j.rulesAfter([]string{"option_open"}) }

func (j *job) rulesAfter(after []string) runner.JobRules {
	return runner.JobRules{Scheduled: true, Calendar: j.slot.calendar, Anchor: j.slot.anchor, Zone: j.slot.zone,
		Offset: j.slot.offset, After: after, RunBound: j.slot.runBound, RestartSensitive: j.slot.restartSensitive}
}

// Skipped names, one line each, what the last run wrote no row for: a JP entry and a US entry with no chain.
// JobResult has no text, so this is where a skipped entry is named and never silent.
func (j *job) Skipped() []string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return append([]string(nil), j.skipped...)
}

// usEntries are the US stock entries, sorted by symbol; jp names the Japanese ones.
func (j *job) split() (us []jobs.WatchEntry, jp []string) {
	for _, e := range j.entries {
		switch {
		case e.Issuer == "":
			jp = append(jp, "entry "+e.Contract.Symbol+": no issuer, no candidates")
		case e.Market == "JP":
			jp = append(jp, "JP entry "+e.Issuer+": no option chain yet, no row")
		case e.Market == "US" && kindOfSec(e.Contract.SecType) == instrumentclass.KindStock:
			us = append(us, e)
		}
	}
	sort.Slice(us, func(a, b int) bool { return us[a].Contract.Symbol < us[b].Contract.Symbol })
	return us, jp
}

// Plan returns one key per US stock entry and the hash of the plan.
func (j *job) Plan(_ context.Context, day contracts.Day) ([]contracts.ExpectedKey, string, error) {
	us, _ := j.split()
	keys := make([]contracts.ExpectedKey, 0, len(us))
	ids := make([]string, 0, len(us))
	for _, e := range us {
		keys = append(keys, contracts.ExpectedKey{DatasetID: datasetID, SubjectKey: e.Issuer})
		ids = append(ids, e.Issuer)
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\n%d\n%s\n%s", j.m.ID, j.m.Version, day, strings.Join(ids, "\n"))))
	return keys, hex.EncodeToString(sum[:]), nil
}

// Run reads the stores, evaluates every watched US underlying and writes the rows of the day under a new run id
// (one UUID text per Run). Nothing is written when a read fails. With the shadow set it then also writes the
// strategy results of the put rows (shadow.go); that never fails the run.
//

func (j *job) Run(ctx context.Context, day contracts.Day, keys []contracts.ExpectedKey) contracts.JobResult {
	us, _ := j.split()
	if _, partial := j.narrow(us, keys); partial {
		return j.run(ctx, day, keys)
	}
	return j.once(ctx, day, func() contracts.JobResult { return j.run(ctx, day, keys) })
}

//nolint:funlen // the body of Run, unchanged
func (j *job) run(ctx context.Context, day contracts.Day, keys []contracts.ExpectedKey) contracts.JobResult {
	all, skipped := j.split()
	us, partial := j.narrow(all, keys)
	src := newSourceRun(j, day)
	defer func() {
		skipped = append(skipped, src.finish()...)
		j.mu.Lock()
		j.skipped = skipped
		j.mu.Unlock()
	}()
	days, windows, err := sessionDays(ctx, j.st.SessionDays, j.slot.calendar, day)
	if err != nil {
		return fail("read_session_days_failed", err)
	}
	ulist, missing, err := j.locate(ctx, day, us)
	if err != nil {
		return fail("read_chain_catalog_failed", err)
	}
	for _, s := range missing {
		skipped = append(skipped, "US entry "+s+": no chain day of option_eod, no row")
	}
	src.nNone = len(missing)
	src.begin(ctx, days, windows)
	rate, rateDay, err := j.rate(ctx, day)
	if err != nil {
		return fail("read_rate_failed", err)
	}
	now := j.clk.Now().UTC()
	params := j.runParams(ctx, now)
	src.params = params
	var rows []store.Candidate
	shadow := newShadow(j.st)
	for _, ul := range ulist {
		entry := entryOf(us, ul.issuer)
		ch, err := src.chain(ctx, ul, entry, false)
		if err != nil {
			return fail("read_chain_failed", err)
		}
		ul.chainDay = ch.chainDay
		spot, quotes := ch.spot, ch.quotes
		info, ev, err := j.earnings(ctx, entry, ul.chainDay)
		if err != nil {
			return fail("read_earnings_failed", err)
		}
		accts, err := j.accounts(ctx, ul.symbol, days)
		if err != nil {
			return fail("read_account_failed", err)
		}
		inputs := []contracts.Day{ul.chainDay}
		if info != nil {
			inputs = append(inputs, info.RowDay)
		}
		for _, a := range accts {
			inputs = append(inputs, a.CaptureDay)
		}
		in := compute.CandidateInput{
			RunDay: day, RunAt: now, ChainDay: ul.chainDay, SessionDays: trimSessionDays(days, inputs...), Underlying: ul.symbol,
			Spot: spot, Quotes: quotes, BuyPrice: entry.BuyPrice, SalePrice: entry.SalePrice, Earnings: info,
			Rate: rate, RateDay: rateDay, Accounts: accts, Kinds: []compute.CandidateKind{compute.KindShortPut},
		}
		shadow.add(in, ul, ev)
		for _, c := range j.rule.Evaluate(in, params) {
			ch.addMarks(&c)
			addBuySourceMark(&c, entry)
			row, err := toStoreRow(c, day, ul, ev, now)
			if err != nil {
				return fail("map_candidate_failed", err)
			}
			rows = append(rows, row)
		}
	}
	rows, err = j.withCarried(ctx, rows, partial, day, all, us, now, compute.KindShortPut)
	if err != nil {
		return fail("read_previous_rows_failed", err)
	}
	if err := rankRun(rows); err != nil {
		return fail("rank_candidates_failed", err)
	}
	setRunID(day, rows)
	n, err := j.insertRows(ctx, rows, partial)
	if err != nil {
		return fail("write_candidates_failed", err)
	}
	if j.slotTaken(n, partial, rows) {
		j.logSkipped(ctx, day)
		return contracts.JobResult{}
	}
	shadow.write(ctx, rows)
	res := contracts.JobResult{Returned: len(rows)}
	for _, r := range rows {
		if r.Status == "ok" {
			res.Usable++
		}
	}
	return res
}

func entryOf(us []jobs.WatchEntry, issuer string) jobs.WatchEntry {
	for _, e := range us {
		if e.Issuer == issuer {
			return e
		}
	}
	return jobs.WatchEntry{}
}

// WithSettingsVersion sets f on a job built by New, NewWithCalls or NewJP and returns the same job; any other job is an
// error. Call it once per job. A run calls f once at its start, before any row is built and also when it writes no
// row, with the run's instant (the same instant the run then stamps on its rows), and writes the value as
// SettingsVersion on every row of the run, whatever its kind. A nil f, or an error from f, writes nil rows, the run
// goes on and one slog line with component jobs and status degraded is logged. The job resolves no parameter.
func WithSettingsVersion(jb contracts.Job, f SettingsVersionFunc) (contracts.Job, error) {
	var base *job
	var jp *jpJob
	switch j := jb.(type) {
	case *job:
		base = j
	case *jpJob:
		base, jp = j.job, j
	case *callsJob:
		base = j.job
	default:
		return nil, errors.New("optioncandidates: WithSettingsVersion takes a job built by New, NewWithCalls or NewJP")
	}
	if f != nil {
		r := &settingsRun{f: f, clk: base.clk}
		base.st.SessionDays = settingsDays{inner: base.st.SessionDays, r: r}
		if base.st.Candidates != nil {
			base.st.Candidates = settingsRows{inner: base.st.Candidates, r: r}
		}
		if jp != nil {
			jp.rows = settingsJPRows{inner: jp.rows, r: r}
		}
		if base.st.Results != nil {
			base.st.Results = settingsResults{inner: base.st.Results, r: r}
		}
		base.clk = settingsClock{r: r}
	}
	return jb, nil
}

// settingsRun is the state of the current run of a job with a settings function. Both Run methods read the
// session days first, once, before anything else (a seam of job.go, so the run bodies stay as they are): that
// read starts the run here, asks f once and pins the run's instant, which the run takes next from its clock.
// Runs of one job do not overlap.
type settingsRun struct {
	f   SettingsVersionFunc
	clk clock.Clock

	mu     sync.Mutex
	pinned time.Time
	v      *int64
}

func (r *settingsRun) start(ctx context.Context) {
	at := r.clk.Now().UTC()
	v, err := r.f(ctx, at)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pinned, r.v = at, nil
	if err != nil {
		slog.Warn("settings version unavailable, rows carry none", "component", "jobs", "status", "degraded",
			"job", "option_candidates", "err", err)
		return
	}
	r.v = &v
}

type settingsDays struct {
	inner store.SessionDayReader
	r     *settingsRun
}

func (d settingsDays) SessionDays(ctx context.Context, cal string, from, to contracts.Day) ([]contracts.SessionDay, error) {
	d.r.start(ctx)
	return d.inner.SessionDays(ctx, cal, from, to)
}

// settingsClock answers the pinned instant once, then the clock.
type settingsClock struct{ r *settingsRun }

func (c settingsClock) Now() time.Time {
	c.r.mu.Lock()
	defer c.r.mu.Unlock()
	if !c.r.pinned.IsZero() {
		at := c.r.pinned
		c.r.pinned = time.Time{}
		return at
	}
	return c.r.clk.Now()
}

// insertRows writes the rows of a US run with the currency of the job source, so a new row is never null. A store
// without the per-currency writer keeps the plain write.
func (j *job) insertRows(ctx context.Context, rows []store.Candidate, partial bool) (int, error) {
	w, ok := j.st.Candidates.(candidatecur.Writer)
	if !ok {
		return j.st.Candidates.InsertCandidates(ctx, rows)
	}
	out := make([]candidatecur.Row, len(rows))
	for i, r := range rows {
		out[i] = candidatecur.Row{Candidate: r, Currency: j.m.Source.Currency, Slot: j.slotKey()}
		if partial {
			out[i].Slot = "" // the slot ran: this run adds to it
		}
	}
	return w.InsertCandidatesIn(ctx, out)
}

// settingsRows stamps the version of the run on every row it writes.
type settingsRows struct {
	inner store.CandidateWriter
	r     *settingsRun
}

func (w settingsRows) InsertCandidates(ctx context.Context, rows []store.Candidate) (int, error) {
	w.r.mu.Lock()
	v := w.r.v
	w.r.mu.Unlock()
	stamped := make([]store.Candidate, len(rows))
	copy(stamped, rows)
	for i := range stamped {
		stamped[i].SettingsVersion = v
	}
	return w.inner.InsertCandidates(ctx, stamped)
}

// InsertCandidatesIn stamps the version as InsertCandidates does and passes the currency on; an inner store
// without the per-currency writer gets the plain write.
func (w settingsRows) InsertCandidatesIn(ctx context.Context, rows []candidatecur.Row) (int, error) {
	inner, ok := w.inner.(candidatecur.Writer)
	if !ok {
		plain := make([]store.Candidate, len(rows))
		for i, r := range rows {
			plain[i] = r.Candidate
		}
		return w.InsertCandidates(ctx, plain)
	}
	w.r.mu.Lock()
	v := w.r.v
	w.r.mu.Unlock()
	stamped := make([]candidatecur.Row, len(rows))
	copy(stamped, rows)
	for i := range stamped {
		stamped[i].SettingsVersion = v
	}
	return inner.InsertCandidatesIn(ctx, stamped)
}

// settingsJPRows stamps the version of the run on every row the JP job writes.
type settingsJPRows struct {
	inner candidatecur.Writer
	r     *settingsRun
}

func (w settingsJPRows) InsertCandidatesIn(ctx context.Context, rows []candidatecur.Row) (int, error) {
	w.r.mu.Lock()
	v := w.r.v
	w.r.mu.Unlock()
	stamped := make([]candidatecur.Row, len(rows))
	copy(stamped, rows)
	for i := range stamped {
		stamped[i].SettingsVersion = v
	}
	return w.inner.InsertCandidatesIn(ctx, stamped)
}

// slotKey names the run slot of the job in the database claim: the job id and its scope.
func (j *job) slotKey() string { return j.m.ID + "/" + j.scope }

// slotWriter reports whether the candidate store claims the slot with the rows, so that a write of no rows
// means another process already holds the slot.
func (j *job) slotWriter() bool {
	_, ok := j.st.Candidates.(candidatecur.Writer)
	return ok
}
