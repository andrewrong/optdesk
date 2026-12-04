package fxrefresh

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"strings"
	"sync"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"
	"github.com/pelletier/go-toml/v2"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/fxpairs"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/sources"
	"github.com/andrewrong/optdesk/internal/store/bar"
)

const (
	datasetID      = "obs.fx_rate"
	sourceMidpoint = "ibkr_midpoint"
	sourceFred     = "fred_h10"
	dayLayout      = "2006-01-02"
)

//go:embed job.toml
var manifestBytes []byte

var _ NewFxRefreshFunc = New

type manifest struct {
	Version      int    `toml:"version"`
	ID           string `toml:"id"`
	DurationDays int    `toml:"duration_days"`
	// Sources is the rank: the first is the primary, every later one a fill source.
	Sources          []string `toml:"sources"`
	FillLookbackDays int      `toml:"fill_lookback_days"`
	// Pairs is the pair list; without a [[pair]] entry it is fxpairs.Default.
	Pairs    []fxpairs.Pair `toml:"pair"`
	Schedule struct {
		Calendar string `toml:"calendar"`
		Anchor   string `toml:"anchor"`
		Offset   string `toml:"offset"`
		RunBound string `toml:"run_bound"`
	} `toml:"schedule"`
}

type typedError struct {
	kind contracts.ErrorKind
	err  error
}

func (e *typedError) Error() string             { return e.err.Error() }
func (e *typedError) Unwrap() error             { return e.err }
func (e *typedError) Kind() contracts.ErrorKind { return e.kind }

func newErr(kind contracts.ErrorKind, format string, a ...any) contracts.TypedError {
	return &typedError{kind: kind, err: fmt.Errorf("fxrefresh: "+format, a...)}
}

// asTyped returns err unchanged when it is a TypedError, else wraps it with kind.
func asTyped(err error, kind contracts.ErrorKind) contracts.TypedError {
	if te, ok := errors.AsType[contracts.TypedError](err); ok {
		return te
	}
	return &typedError{kind: kind, err: err}
}

type job struct {
	m        manifest
	primary  sources.Adapter // the ibkr_midpoint step fetches through it
	offset   time.Duration
	runBound time.Duration
	b        shared.ContractResolver
	book     shared.ConIDBook // master.instrument_identifier, when w keeps it; nil means the adapter resolves every time
	mu       sync.Mutex
	conIDs   map[string]int64 // con id of a pair after one lookup
	w        bar.FxRateWriter
	r        bar.FxRateReader
	clk      clock.Clock
	log      *slog.Logger
	second   sources.Source // the fill source; nil means no fill
	pairs    []fxpairs.Pair
}

// New builds the fx_refresh job from the embedded job.toml: one key per listed pair, {obs.fx_rate, pair}.
func New(b broker.Broker, h broker.HistoryClient, w bar.FxRateWriter, r bar.FxRateReader, clk clock.Clock) (contracts.Job, error) {
	if b == nil || h == nil || w == nil || r == nil || clk == nil {
		return nil, errors.New("fxrefresh: broker, history client, writer, reader and clock are required")
	}
	return build(manifestBytes, b, h, w, r, clk)
}

// build is New over the bytes of a manifest.
func build(raw []byte, b broker.Broker, h broker.HistoryClient, w bar.FxRateWriter, r bar.FxRateReader, clk clock.Clock) (contracts.Job, error) {
	var m manifest
	if err := toml.Unmarshal(raw, &m); err != nil {
		return nil, errors.New("fxrefresh: manifest: not valid TOML")
	}
	if m.ID == "" || m.DurationDays <= 0 || m.Schedule.Calendar == "" {
		return nil, errors.New("fxrefresh: manifest: id, duration_days and schedule.calendar are required")
	}
	if err := checkSources(m); err != nil {
		return nil, err
	}
	if len(m.Pairs) == 0 {
		m.Pairs = fxpairs.Default()
	}
	if err := fxpairs.Validate(m.Pairs); err != nil {
		return nil, fmt.Errorf("fxrefresh: manifest: %w", err)
	}
	book, _ := w.(shared.ConIDBook)
	j := &job{b: b, book: book, conIDs: map[string]int64{}, m: m, w: w, r: r, clk: clk, log: slog.Default(), pairs: m.Pairs}
	j.primary = shared.NewIBKRAdapter(b, h, shared.IdentifierFunc(j.lookup), clk)
	var err error
	if j.offset, err = time.ParseDuration(m.Schedule.Offset); err != nil {
		return nil, errors.New("fxrefresh: manifest: schedule.offset is not a duration")
	}
	if j.runBound, err = time.ParseDuration(m.Schedule.RunBound); err != nil {
		return nil, errors.New("fxrefresh: manifest: schedule.run_bound is not a duration")
	}
	return j, nil
}

// checkSources refuses a rank that is empty, does not start with the primary or names a source the job cannot serve.
func checkSources(m manifest) error {
	if len(m.Sources) == 0 || m.Sources[0] != sourceMidpoint {
		return fmt.Errorf("fxrefresh: manifest: sources must start with %s", sourceMidpoint)
	}
	for _, s := range m.Sources {
		if s != sourceMidpoint && s != sourceFred {
			return fmt.Errorf("fxrefresh: manifest: unknown source %q", s)
		}
	}
	if m.FillLookbackDays <= 0 {
		return errors.New("fxrefresh: manifest: fill_lookback_days must be positive")
	}
	return nil
}

// ID is the job id of the manifest.
func (j *job) ID() string { return j.m.ID }

// Schedule is the slot of the manifest as plain values.
func (j *job) Schedule() (calendarID, anchor, zone string, offset time.Duration) {
	return j.m.Schedule.Calendar, j.m.Schedule.Anchor, "", j.offset
}

// RunBound is the longest time one run may take.
func (j *job) RunBound() time.Duration { return j.runBound }

// RestartSensitive is false: a rerun is idempotent.
func (j *job) RestartSensitive() bool { return false }

// Plan returns one key per listed pair and the hash of the plan.
func (j *job) Plan(_ context.Context, day contracts.Day) ([]contracts.ExpectedKey, string, error) {
	keys := make([]contracts.ExpectedKey, 0, len(j.pairs))
	names := make([]string, 0, len(j.pairs))
	for _, p := range j.pairs {
		keys = append(keys, contracts.ExpectedKey{DatasetID: datasetID, SubjectKey: p.Pair})
		names = append(names, p.Pair)
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\n%d\n%s\n%s", j.m.ID, j.m.Version, day, strings.Join(names, ","))))
	return keys, hex.EncodeToString(sum[:]), nil
}

// Run upserts the days of the MIDPOINT answer that end on day, by key, with writtenBy "fx_refresh:<day>".
// A differing stored rate is replaced, an equal one is untouched, an empty answer replaces nothing.
// After that step, whatever its result, the fill source (when attached) stores the days the table has no row for;
// the result is the primary's.
func (j *job) Run(ctx context.Context, day contracts.Day, keys []contracts.ExpectedKey) contracts.JobResult {
	res := j.runPrimary(ctx, day, keys)
	j.fill(ctx, day)
	return res
}

func (j *job) runPrimary(ctx context.Context, day contracts.Day, keys []contracts.ExpectedKey) contracts.JobResult {
	if _, err := time.Parse(dayLayout, string(day)); err != nil {
		return contracts.JobResult{Err: newErr(contracts.Permanent, "bad day")}
	}
	up, ok := j.w.(bar.FxRateUpserter)
	if !ok {
		return contracts.JobResult{Err: newErr(contracts.Retryable, "the bar store is not available (%s is not set): no rate can be written", bar.DSNEnvBar)}
	}
	var res contracts.JobResult
	for _, k := range keys {
		p, ok := j.pairOf(k.SubjectKey)
		if !ok {
			return contracts.JobResult{Err: newErr(contracts.Permanent, "unknown key %q", k.SubjectKey)}
		}
		returned, terr := j.runPair(ctx, up, p, day)
		res.Returned += returned
		if returned > 0 {
			res.Usable++
		}
		if terr != nil {
			res.Err = terr
		}
	}
	return res
}

func (j *job) pairOf(name string) (fxpairs.Pair, bool) {
	for _, p := range j.pairs {
		if p.Pair == name {
			return p, true
		}
	}
	return fxpairs.Pair{}, false
}

func (j *job) runPair(ctx context.Context, up bar.FxRateUpserter, p fxpairs.Pair, day contracts.Day) (int, contracts.TypedError) {
	pair := p.Pair
	now := j.clk.Now().UTC()
	days, err := j.windowDays(ctx, pair, day)
	if err != nil {
		return 0, asTyped(err, contracts.Retryable)
	}
	to, err := time.Parse(dayLayout, string(day))
	if err != nil {
		return 0, newErr(contracts.Permanent, "bad day")
	}
	from := contracts.Day(to.AddDate(0, 0, 1-days).Format(dayLayout))
	if terr := j.ensureConID(ctx, p); terr != nil {
		return 0, terr
	}
	bars, err := j.primary.Fetch(ctx, sources.SeriesRequest{Kind: sources.KindFX, Key: pair, From: from, To: day})
	if err != nil {
		return 0, asTyped(err, contracts.Retryable)
	}
	var rows []contracts.FxRate
	for _, b := range bars {
		d, err := time.Parse(dayLayout, string(b.Day))
		if err != nil {
			return 0, newErr(contracts.Permanent, "bad bar day")
		}
		closePx := b.Values["close"]
		if v, ok := new(big.Rat).SetString(closePx); !ok || v.Sign() <= 0 {
			return 0, newErr(contracts.Permanent, "bar close is not a positive decimal")
		}
		if b.Day > day {
			continue
		}
		rows = append(rows, contracts.FxRate{
			Pair: pair, Rate: closePx, RateDay: types.SerializableDate{Time: d}, ReceivedAt: now,
			Source: sourceMidpoint, QuotedAt: now,
		})
	}
	if len(rows) == 0 {
		return 0, nil
	}
	if _, err := up.UpsertFxRates(ctx, rows, "fx_refresh:"+string(day)); err != nil {
		return 0, asTyped(err, contracts.Retryable)
	}
	return len(rows), nil
}

// windowDays is the calendar days from the day after the newest stored rate through day, at least duration_days
// and at most fill_lookback_days; a pair with no stored rate asks duration_days.
func (j *job) windowDays(ctx context.Context, pair string, day contracts.Day) (int, error) {
	last, found, err := j.r.LatestFxRate(ctx, pair, day)
	if err != nil {
		return 0, err
	}
	if !found {
		return j.m.DurationDays, nil
	}
	to, err := time.Parse(dayLayout, string(day))
	if err != nil {
		return 0, err
	}
	n := int(to.Sub(last.RateDay.Time) / (24 * time.Hour))
	return min(max(n, j.m.DurationDays), j.m.FillLookbackDays), nil
}
