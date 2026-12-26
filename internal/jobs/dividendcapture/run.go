// Package dividendcapture is the dividend_capture job: once per XNYS session day it writes one
// obs.dividend_expectation row per watch entry (docs/design/event-sources.md Decisions 2, 5, 6 and 7).
package dividendcapture

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"
	"github.com/pelletier/go-toml/v2"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/dividend"
	"github.com/andrewrong/optdesk/internal/store/fundkey"
)

//go:embed job.toml
var manifestBytes []byte

const (
	datasetID = "obs.dividend_expectation"
	dayLayout = "2006-01-02"
)

var _ NewDividendCaptureFunc = New

type manifest struct {
	Version       int      `toml:"version"`
	ID            string   `toml:"id"`
	PassedMarkets []string `toml:"passed_markets"`
	Schedule      struct {
		Calendar         string `toml:"calendar"`
		Anchor           string `toml:"anchor"`
		Zone             string `toml:"zone"`
		Offset           string `toml:"offset"`
		RunBound         string `toml:"run_bound"`
		RestartSensitive bool   `toml:"restart_sensitive"`
	} `toml:"schedule"`
}

type job struct {
	m        manifest
	passed   map[string]bool
	offset   time.Duration
	runBound time.Duration
	ref      broker.ReferenceClient
	res      store.InstrumentResolver
	w        dividend.Writer
	r        dividend.Reader
	entries  []jobs.WatchEntry
	clk      clock.Clock
	loc      *time.Location

	// memo holds, per day, the result of the first Run of this instance: one Plan makes one Dividends call.
	mu   sync.Mutex
	memo map[contracts.Day]contracts.JobResult
	// unanswered holds, per day, the issuers the run of the day got no answer for, and why.
	unanswered map[contracts.Day]unanswered
}

type unanswered struct {
	issuers []string
	cause   contracts.TypedError
}

type typedError struct {
	kind contracts.ErrorKind
	msg  string
}

func (e *typedError) Error() string             { return e.msg }
func (e *typedError) Kind() contracts.ErrorKind { return e.kind }

func asTyped(err error, kind contracts.ErrorKind) contracts.TypedError {
	if te, ok := errors.AsType[contracts.TypedError](err); ok {
		return te
	}
	return &typedError{kind, err.Error()}
}

// New builds the dividend_capture job from the embedded job.toml, whose passed_markets key names the markets
// that are asked.
func New(
	ref broker.ReferenceClient, res store.InstrumentResolver, w dividend.Writer, r dividend.Reader,
	entries []jobs.WatchEntry, clk clock.Clock,
) (contracts.Job, error) {
	var m manifest
	if err := toml.Unmarshal(manifestBytes, &m); err != nil {
		return nil, errors.New("dividendcapture: manifest is invalid")
	}
	return newWith(ref, res, w, r, entries, clk, m.PassedMarkets)
}

// newWith is New with the passed markets given, for a test that needs another set than the manifest's.
func newWith(
	ref broker.ReferenceClient, res store.InstrumentResolver, w dividend.Writer, r dividend.Reader,
	entries []jobs.WatchEntry, clk clock.Clock, passed []string,
) (contracts.Job, error) {
	if ref == nil || res == nil || w == nil || r == nil || clk == nil {
		return nil, errors.New("dividendcapture: client, resolver, writer, reader and clock are required")
	}
	var m manifest
	if err := toml.Unmarshal(manifestBytes, &m); err != nil || m.ID == "" {
		return nil, errors.New("dividendcapture: manifest is invalid")
	}
	loc, lerr := time.LoadLocation(m.Schedule.Zone)
	if lerr != nil {
		return nil, errors.New("dividendcapture: manifest: zone is invalid")
	}
	// The offset is optional: a job that runs once per market takes it from the market (WithMarket).
	off, err1 := optionalDuration(m.Schedule.Offset)
	bound, err2 := time.ParseDuration(m.Schedule.RunBound)
	if err1 != nil || err2 != nil || m.Schedule.Calendar == "" {
		return nil, errors.New("dividendcapture: manifest: schedule is invalid")
	}
	p := map[string]bool{}
	for _, mk := range passed {
		if mk != "US" && mk != "JP" {
			return nil, errors.New("dividendcapture: passed_markets holds US or JP only")
		}
		p[mk] = true
	}
	seen := map[string]bool{}
	for _, e := range entries {
		if e.Issuer == "" || seen[e.Issuer] {
			return nil, errors.New("dividendcapture: an entry needs a unique issuer")
		}
		if e.Market != "US" && e.Market != "JP" {
			return nil, errors.New("dividendcapture: market must be US or JP")
		}
		seen[e.Issuer] = true
	}
	return &job{m: m, passed: p, offset: off, runBound: bound, ref: ref, res: res, w: w, r: r, entries: entries, clk: clk, loc: loc,
		memo: map[contracts.Day]contracts.JobResult{}}, nil
}

// ID is the job id of the manifest.
func (j *job) ID() string { return j.m.ID }

// Rules is the one declaration of the slot, the run bound and the restart rule of the job. A re-run is safe
// (RestartSensitive is false): a rerun of the day replaces the rows by key.
func (j *job) Rules() runner.JobRules {
	s := j.m.Schedule
	return runner.JobRules{Scheduled: true, Calendar: s.Calendar, Anchor: s.Anchor, Zone: s.Zone, Offset: j.offset, RunBound: j.runBound}
}

// Plan returns one key per watch entry and the hash of the plan.
func (j *job) Plan(_ context.Context, day contracts.Day) ([]contracts.ExpectedKey, string, error) {
	keys := make([]contracts.ExpectedKey, 0, len(j.entries))
	ids := make([]string, 0, len(j.entries))
	for _, e := range j.entries {
		keys = append(keys, contracts.ExpectedKey{DatasetID: datasetID, SubjectKey: e.Issuer})
		ids = append(ids, e.Issuer)
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\n%d\n%s\n%s", j.m.ID, j.m.Version, day, strings.Join(ids, "\n"))))
	return keys, hex.EncodeToString(sum[:]), nil
}

func (j *job) entryOf(issuer string) (jobs.WatchEntry, bool) {
	for _, e := range j.entries {
		if e.Issuer == issuer {
			return e, true
		}
	}
	return jobs.WatchEntry{}, false
}

// resolve gives the instrument id of an entry through the ibkr_conid identifier.
func (j *job) resolve(ctx context.Context, e jobs.WatchEntry) (int, error) {
	c := e.Contract
	spec := store.InstrumentSpec{Type: "stock", Name: c.Symbol, Currency: c.Currency, Status: "active", PriceIncrement: "0.01", LotSize: "1"}
	id, err := j.res.ResolveInstrument(ctx, store.Identifier{Scheme: "ibkr_conid", Value: strconv.FormatInt(c.ConID, 10)}, spec, nil)
	return int(id), err
}

// Postcondition is true when a row exists for the day and the subject key.
func (j *job) Postcondition(ctx context.Context, day, dataset, subjectKey string) (bool, error) {
	if dataset != datasetID {
		return false, fmt.Errorf("dividendcapture: unknown dataset %q", dataset)
	}
	e, ok := j.entryOf(subjectKey)
	if !ok {
		return false, fmt.Errorf("dividendcapture: unknown subject %q", subjectKey)
	}
	id, err := j.resolve(ctx, e)
	if err != nil {
		id = int(e.Contract.ConID) // the key a resolve_failed row carries
	}
	rows, err := j.r.Dividends(ctx, id, contracts.Day(day), contracts.Day(day))
	if err != nil {
		return false, fmt.Errorf("dividendcapture: dividends: %w", err)
	}
	return len(rows) > 0, nil
}

type target struct {
	e  jobs.WatchEntry
	id int
}

// Run writes the rows of day by key: it makes one Dividends call for the entries of the passed markets and
// upserts one row per call, so a rerun replaces what the broker now says. A day before the clock's date in
// the manifest zone is a replay. The first Run of an instance and day does the work and every later Run of the
// same instance and day returns that result, a failure included, without a broker call. A stock that fails
// does not stop the others.
func (j *job) Run(ctx context.Context, day contracts.Day, _ []contracts.ExpectedKey) contracts.JobResult {
	sd, err := time.Parse(dayLayout, string(day))
	if err != nil {
		return contracts.JobResult{Err: &typedError{contracts.Permanent, "dividendcapture: bad day"}}
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if res, ok := j.memo[day]; ok {
		return res
	}
	res := j.fetchAndWrite(ctx, day, sd)
	j.memo[day] = res
	return res
}

func (j *job) fetchAndWrite(ctx context.Context, day contracts.Day, sd time.Time) contracts.JobResult {
	up, ok := j.w.(fundkey.DividendUpserter)
	if !ok {
		return contracts.JobResult{Err: &typedError{contracts.Retryable, "dividendcapture: the dividend store has no UpsertDividends"}}
	}
	now := j.clk.Now().UTC()
	replay := string(day) < j.clk.Now().In(j.loc).Format(dayLayout)
	base := func(t target) contracts.DividendExpectation {
		return contracts.DividendExpectation{
			Attempt: 1, InstrumentID: t.id, Issuer: t.e.Issuer, Currency: t.e.Contract.Currency,
			SessionDay: types.SerializableDate{Time: sd}, ReceivedAt: now, Source: "none",
		}
	}
	var rows []contracts.DividendExpectation
	var ask []target
	for _, e := range j.entries {
		t := target{e: e}
		id, rerr := j.resolve(ctx, e)
		if rerr != nil {
			// The resolve failed: the row is keyed by the con id, the key the watch list holds.
			row := base(target{e: e, id: int(e.Contract.ConID)})
			row.Status, row.ErrorCode = "error", "resolve_failed"
			rows = append(rows, row)
			continue
		}
		t.id = id
		if !j.passed[e.Market] {
			row := base(t)
			row.Status = "unsupported"
			rows = append(rows, row)
			continue
		}
		ask = append(ask, t)
	}
	asked, cause := j.ask(ctx, ask, base)
	rows = append(rows, asked...)
	j.note(day, rows, cause)
	return j.write(ctx, up, replay, "dividend_capture:"+string(day), rows)
}

// ask makes the one Dividends call and turns each answer into a row.
func (j *job) ask(ctx context.Context, ts []target, base func(target) contracts.DividendExpectation,
) ([]contracts.DividendExpectation, error) {
	if len(ts) == 0 {
		return nil, nil
	}
	cs := make([]broker.Contract, len(ts))
	for i, t := range ts {
		cs[i] = t.e.Contract
	}
	got, err := j.ref.Dividends(ctx, cs)
	fail := err != nil || len(got) != len(ts)
	code := "request_failed"
	if err == nil && fail {
		code = "bad_answer"
	}
	out := make([]contracts.DividendExpectation, 0, len(ts))
	for i, t := range ts {
		row := base(t)
		if fail {
			row.Status, row.ErrorCode = "error", code
		} else {
			row = fill(row, got[i])
		}
		out = append(out, row)
	}
	return out, err
}

// note keeps the issuers of the error rows of the run of day. The caller holds mu.
func (j *job) note(day contracts.Day, rows []contracts.DividendExpectation, cause error) {
	var u unanswered
	for _, row := range rows {
		if row.Status == "error" {
			u.issuers = append(u.issuers, row.Issuer)
		}
	}
	if len(u.issuers) > 0 {
		if cause == nil {
			cause = &typedError{contracts.Retryable, "dividendcapture: no answer for a stock"}
		}
		u.cause = asTyped(cause, contracts.Retryable)
	}
	if j.unanswered == nil {
		j.unanswered = map[contracts.Day]unanswered{}
	}
	j.unanswered[day] = u
}

// Failures are the issuers the last run of day got no answer for, and why; none when all were answered. The run of the
// job as a whole may have no error.
func (j *job) Failures(day contracts.Day) ([]string, contracts.TypedError) {
	j.mu.Lock()
	defer j.mu.Unlock()
	u := j.unanswered[day]
	return u.issuers, u.cause
}

func text(v *float64) *string {
	if v == nil {
		return nil
	}
	s := strconv.FormatFloat(*v, 'f', -1, 64)
	return &s
}

// fill sets the row from one answer: present needs a parsable ex-date and an amount, else it is no_value.
func fill(row contracts.DividendExpectation, p broker.DividendProjection) contracts.DividendExpectation {
	row.Source = "ibkr_tick_456"
	switch p.Status {
	case broker.DividendOK:
		var ex time.Time
		perr := errors.New("no date")
		if p.NextExDate != nil {
			ex, perr = time.Parse("20060102", *p.NextExDate)
		}
		if perr != nil || p.NextAmount == nil {
			row.Status = "no_value"
			return row
		}
		row.Status = "present"
		row.Past12M, row.Next12M, row.NextAmount = text(p.Past12m), text(p.Next12m), text(p.NextAmount)
		row.NextExDate = &types.SerializableDate{Time: ex}
	case broker.DividendNoValue:
		row.Status = "no_value"
	case broker.DividendTimeout:
		row.Status, row.ErrorCode = "error", "timeout"
	case broker.DividendError:
		fallthrough
	default:
		row.Status, row.ErrorCode = "error", "error_status"
		if p.ErrorCode != 0 {
			row.ErrorCode = "ibkr_" + strconv.Itoa(p.ErrorCode)
		}
	}
	return row
}

// write upserts every row, one row per call, keeps going after a refused row (logged and not counted as
// returned) and reports the first refusal as Retryable.
func (j *job) write(ctx context.Context, up fundkey.DividendUpserter, replay bool, writtenBy string, rows []contracts.DividendExpectation) contracts.JobResult {
	put := up.UpsertDividends
	if replay {
		put = up.ReplayDividends
	}
	res := contracts.JobResult{}
	for _, row := range rows {
		if _, err := put(ctx, []contracts.DividendExpectation{row}, writtenBy); err != nil {
			slog.Warn("dividendcapture: a row was refused", "instrument_id", row.InstrumentID, "issuer", row.Issuer, "error", err.Error())
			if res.Err == nil {
				res.Err = asTyped(err, contracts.Retryable)
			}
			continue
		}
		res.Returned++
		if row.Status == "present" || row.Status == "no_value" {
			res.Usable++
		}
	}
	return res
}

// optionalDuration parses s as a duration; an empty s is zero.
func optionalDuration(s string) (time.Duration, error) {
	if s == "" {
		return 0, nil
	}
	return time.ParseDuration(s)
}

// Forget drops what the runs of day did, so that the next Run asks again: a new try of the work ledger.
func (j *job) Forget(day contracts.Day) {
	j.mu.Lock()
	defer j.mu.Unlock()
	delete(j.memo, day)
}
