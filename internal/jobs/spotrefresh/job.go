package spotrefresh

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/store"
)

// DatasetID is the dataset of the keys of the job and of the rows it writes.
const DatasetID = "obs.spot_price"

// IDPrefix starts the id of every job of the package; the market, in lower case, follows.
const IDPrefix = "spot_refresh_"

// Lister gives the entries of the watch list; the job keeps those of its market that are stocks or indices.
type Lister interface {
	Entries(ctx context.Context) ([]jobs.WatchEntry, error)
}

// Writer stores the rows of the cache: one row per instrument, a row replacing the one the instrument has.
type Writer interface {
	UpsertSpotPrices(ctx context.Context, rows []contracts.SpotPrice) error
}

// Deps is what the jobs read and write.
type Deps struct {
	Broker   broker.Broker
	Calendar clock.Calendar
	Resolver store.InstrumentResolver
	Writer   Writer
	Lister   Lister
	Clock    clock.Clock
}

func (d Deps) check() error {
	if d.Broker == nil || d.Calendar == nil || d.Resolver == nil || d.Writer == nil || d.Lister == nil || d.Clock == nil {
		return errors.New("spotrefresh: broker, calendar, resolver, writer, lister and clock are required")
	}
	return nil
}

// IDs are the job ids of the embedded manifest, one per market.
func IDs() ([]string, error) {
	m, err := parseManifest(manifestBytes)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(m.Markets))
	for i, mk := range m.Markets {
		ids[i] = IDPrefix + mk.idSuffixText
	}
	return ids, nil
}

// New builds the jobs of the embedded job.toml, one per market, in the order of the manifest.
func New(d Deps) ([]contracts.Job, error) {
	return build(manifestBytes, d)
}

func build(raw []byte, d Deps) ([]contracts.Job, error) {
	if err := d.check(); err != nil {
		return nil, err
	}
	m, err := parseManifest(raw)
	if err != nil {
		return nil, err
	}
	out := make([]contracts.Job, len(m.Markets))
	for i, mk := range m.Markets {
		out[i] = &job{m: m, mk: mk, d: d, ids: map[string]int64{}}
	}
	return out, nil
}

type job struct {
	m  manifest
	mk market
	d  Deps

	running sync.Mutex       // held for the length of a round: a slot due meanwhile is skipped
	ids     map[string]int64 // instrument ids by symbol, kept between rounds; read under running only
}

// ID is the job id of the market.
func (j *job) ID() string { return IDPrefix + j.mk.idSuffixText }

func (j *job) interval() time.Duration { return time.Duration(j.m.IntervalMinutes) * time.Minute }

// Schedule starts the job at the open of the session of its calendar.
func (j *job) Schedule() (calendarID, anchor, zone string, offset time.Duration) {
	return j.mk.Calendar, "session_open", "", 0
}

// RunBound is the longest time one run may take: the round budget and a margin for the write.
func (j *job) RunBound() time.Duration {
	return time.Duration(j.m.RoundSeconds)*time.Second + 5*time.Second
}

// RestartSensitive is false: a round is idempotent.
func (j *job) RestartSensitive() bool { return false }

// Repeat is the distance of two starts and the span from the open to the last start.
func (j *job) Repeat() (every, span time.Duration) {
	return j.interval(), time.Duration(j.mk.SpanMinutes) * time.Minute
}

// subject is the key of the slot at the instant: its wall clock in the zone of the market, as HHMM.
func (j *job) subject(at time.Time) string { return at.In(j.mk.loc).Format("1504") }

// KeyDueAt is the slot instant of a key of day (runner.KeyDue): before it the key is held.
func (j *job) KeyDueAt(day, subjectKey string) (time.Time, bool) {
	if len(subjectKey) != 4 {
		return time.Time{}, false
	}
	at, err := time.ParseInLocation("2006-01-02 1504", day+" "+subjectKey, j.mk.loc)
	return at, err == nil
}

type typedError struct {
	kind contracts.ErrorKind
	err  error
}

func (e *typedError) Error() string             { return e.err.Error() }
func (e *typedError) Unwrap() error             { return e.err }
func (e *typedError) Kind() contracts.ErrorKind { return e.kind }

func newErr(kind contracts.ErrorKind, format string, a ...any) contracts.TypedError {
	return &typedError{kind: kind, err: fmt.Errorf(format, a...)}
}

// asTyped returns err unchanged when it is a TypedError, else wraps it with kind.
func asTyped(err error, kind contracts.ErrorKind) contracts.TypedError {
	if te, ok := errors.AsType[contracts.TypedError](err); ok {
		return te
	}
	return &typedError{kind: kind, err: err}
}
