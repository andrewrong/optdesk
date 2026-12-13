package barsrefresh

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/sourceorder"
	"github.com/andrewrong/optdesk/internal/sources"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/bar"
)

const (
	datasetID   = "obs.price_bar"
	basisTrades = "trades"
	dayLayout   = "2006-01-02"
	indexPrefix = "index:"
	stockPrefix = "stock:"
	sourceIbkr  = "ibkr"
	typeStock   = "stock"
	typeIndex   = "index"
)

var _ NewBarsRefreshFunc = New

type typedError struct {
	kind contracts.ErrorKind
	err  error
}

func (e *typedError) Error() string             { return e.err.Error() }
func (e *typedError) Unwrap() error             { return e.err }
func (e *typedError) Kind() contracts.ErrorKind { return e.kind }

func newErr(kind contracts.ErrorKind, format string, a ...any) contracts.TypedError {
	return &typedError{kind: kind, err: fmt.Errorf("barsrefresh: "+format, a...)}
}

// asTyped returns err unchanged when it is a TypedError, else wraps it with kind.
func asTyped(err error, kind contracts.ErrorKind) contracts.TypedError {
	if te, ok := errors.AsType[contracts.TypedError](err); ok {
		return te
	}
	return &typedError{kind: kind, err: err}
}

// target is what one key pulls: the contract to ask for and the identity of its instrument.
type target struct {
	contract broker.Contract
	spec     store.InstrumentSpec
}

type job struct {
	m     Manifest
	b     broker.Broker
	ibkr  sources.Adapter // daily bars of the keys with no yfinance route and the IB steps
	res   store.InstrumentResolver
	book  shared.ConIDBook // master.instrument_identifier, when res keeps it; nil means the broker answers every time
	w     bar.PriceBarWriter
	r     bar.PriceBarReader
	clk   clock.Clock
	keys  []string
	byKey map[string]target
	yf    sources.Adapter    // the yfinance fallback; nil means none (WithFallback)
	cal   clock.Calendar     // the session calendar the fallback filters by
	order sourceorder.Config // the source order; the zero value is the default
	pres  Presence           // decides whether a key has its bar for the day; nil falls back to the stored rows
	log   *slog.Logger
	pause func(ctx context.Context, d time.Duration) error // waits before a history retry; tests replace it

	weekly  shared.Weekly // the keys whose weekly con_id recheck has run
	mu      sync.Mutex
	started map[contracts.Day]map[string]bool // keys that began a first pull, per day
	conIDs  map[string]int64                  // con id of a key after one listed ResolveContract answer
	yfSyms  map[string]string                 // sym_yfinance of a key read from the identifier table
	yfSkip  map[string]bool                   // keys whose table has no sym_yfinance row
}

// New builds the bars_refresh job from the embedded job.toml: one key per watch entry (its Issuer, or sym:<symbol> when it has none) and
// per [[index]] (index:<symbol>).
func New(
	b broker.Broker, h broker.HistoryClient, res store.InstrumentResolver, w bar.PriceBarWriter,
	r bar.PriceBarReader, entries []jobs.WatchEntry, clk clock.Clock,
) (contracts.Job, error) {
	if b == nil || h == nil || res == nil || w == nil || r == nil || clk == nil {
		return nil, errors.New("barsrefresh: broker, history client, resolver, writer, reader and clock are required")
	}
	m, err := DefaultManifest()
	if err != nil {
		return nil, err
	}
	book, _ := res.(shared.ConIDBook)
	j := &job{book: book, m: m, b: b, res: res, w: w, r: r, clk: clk, byKey: map[string]target{}, log: slog.Default(), pause: defaultPause,
		started: map[contracts.Day]map[string]bool{}, conIDs: map[string]int64{}, yfSyms: map[string]string{}, yfSkip: map[string]bool{}}
	j.ibkr = shared.NewIBKRAdapter(b, h, shared.IdentifierFunc(j.lookup), clk)
	add := func(key string, t target) error {
		if key == "" || key == indexPrefix {
			return errors.New("barsrefresh: an entry needs a key")
		}
		if _, dup := j.byKey[key]; dup {
			return fmt.Errorf("barsrefresh: duplicate key %q", key)
		}
		j.keys = append(j.keys, key)
		j.byKey[key] = t
		return nil
	}
	for _, e := range entries {
		key := EntryKey(e)
		if err := add(key, target{contract: e.Contract, spec: specOf(typeStock, e.Contract)}); err != nil {
			return nil, err
		}
	}
	for _, ix := range m.Indexes {
		c := broker.Contract{SecType: ix.SecType, Symbol: ix.Symbol, Exchange: ix.Exchange, Currency: ix.Currency, ConID: ix.ConID}
		if err := add(IndexKey(ix.Symbol), target{contract: c, spec: specOf(typeIndex, c)}); err != nil {
			return nil, err
		}
	}
	for _, s := range m.Stocks {
		c := broker.Contract{SecType: s.SecType, Symbol: s.Symbol, Exchange: s.Exchange, Currency: s.Currency, ConID: s.ConID}
		if err := add(StockKey(s.Symbol), target{contract: c, spec: specOf(typeStock, c)}); err != nil {
			return nil, err
		}
	}
	return j, nil
}

func specOf(typ string, c broker.Contract) store.InstrumentSpec {
	return store.InstrumentSpec{Type: typ, Name: c.Symbol, Currency: c.Currency, Status: "active", PriceIncrement: "0.01", LotSize: "1"}
}

// ID is the job id of the manifest.
func (j *job) ID() string { return j.m.ID }

// Rules is the one declaration of the slot, the run bound and the restart rule of the job. A re-run is safe
// (RestartSensitive is false): a re-run is idempotent: it upserts the same keys and an equal row changes nothing.
func (j *job) Rules() runner.JobRules {
	s := j.m.Schedule
	return runner.JobRules{Scheduled: true, Calendar: s.Calendar, Anchor: s.Anchor, Zone: "", Offset: s.Offset, RunBound: s.RunBound}
}
