// Package underlyingresolve is the underlying_resolve job: it resolves each pending name of the underlying store
// once through the broker and settles it (docs/design/underlyings.md, Decision 7).
package underlyingresolve

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/store/stockreg"
	"github.com/andrewrong/optdesk/internal/store/underlying"
)

type job struct {
	m   Manifest
	b   broker.Broker
	s   underlying.Settler
	clk clock.Clock
	reg stockreg.StockRegistrar // nil: no company data is written
	// market limits the names asked to the markets it takes; nil asks every name.
	market *shared.Market
	log    *slog.Logger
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

// New builds the underlying_resolve job from the embedded job.toml.
func New(b broker.Broker, s underlying.Settler, clk clock.Clock) (contracts.Job, error) {
	if b == nil || s == nil || clk == nil {
		return nil, errors.New("underlyingresolve: broker, settler and clock are required")
	}
	m, err := DefaultManifest()
	if err != nil {
		return nil, err
	}
	return &job{m: m, b: b, s: s, clk: clk, log: slog.Default()}, nil
}

// ID is the job id of the manifest.
func (j *job) ID() string { return j.m.ID }

// Schedule is the slot of the manifest as plain values.
func (j *job) Schedule() (calendarID, anchor, zone string, offset time.Duration) {
	s := j.m.Schedule
	return s.Calendar, s.Anchor, s.Zone, s.Offset
}

// RunBound is the longest time one run may take.
func (j *job) RunBound() time.Duration { return j.m.Schedule.RunBound }

// RestartSensitive is false: a rerun reads the store again and asks only what is still pending.
func (j *job) RestartSensitive() bool { return false }

// due reads the rows to ask: pending, and unresolved for at least retry_days, at most max_names.
func (j *job) due(ctx context.Context) ([]underlying.Row, error) {
	before := j.clk.Now().Add(-time.Duration(j.m.RetryDays) * 24 * time.Hour)
	rows, err := j.s.Pending(ctx, before)
	if err != nil {
		return nil, err
	}
	if j.market != nil {
		rows = slices.DeleteFunc(slices.Clone(rows), func(r underlying.Row) bool {
			return !j.market.Takes(instrumentclass.CalendarOfMarket(instrumentclass.Market(r.Market)))
		})
	}
	if len(rows) > j.m.MaxNames {
		rows = rows[:j.m.MaxNames]
	}
	return rows, nil
}

// WithMarket makes j, a job built by New or NewWithRegistrar, the instance of one market: it runs under m.ID, on the
// calendar and offset of m, and settles only the names of the markets m takes. It returns j.
func WithMarket(j contracts.Job, m shared.Market) (contracts.Job, error) {
	jb, ok := j.(*job)
	if !ok || m.ID == "" || m.Calendar == "" {
		return nil, errors.New("underlyingresolve: a market needs a job built by New, an id and a calendar")
	}
	jb.m.ID = m.ID
	jb.m.Schedule.Calendar, jb.m.Schedule.Zone, jb.m.Schedule.Offset = m.Calendar, m.Zone, m.Offset
	jb.market = &m
	return jb, nil
}

// Plan returns one key per name to ask, at most max_names, and the hash of the plan.
func (j *job) Plan(ctx context.Context, day contracts.Day) ([]contracts.ExpectedKey, string, error) {
	rows, err := j.due(ctx)
	if err != nil {
		return nil, "", fmt.Errorf("underlyingresolve: pending: %w", err)
	}
	keys := make([]contracts.ExpectedKey, 0, len(rows))
	ids := make([]string, 0, len(rows))
	for _, r := range rows {
		keys = append(keys, contracts.ExpectedKey{DatasetID: DatasetID, SubjectKey: r.Key})
		ids = append(ids, r.Key)
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\n%d\n%s\n%s", j.m.ID, j.m.Version, day, strings.Join(ids, "\n"))))
	return keys, hex.EncodeToString(sum[:]), nil
}

// Run asks the broker once for each key that is still due and settles it. Returned counts the names asked; Usable
// counts those that need no retry: settled, or changed by the owner meanwhile (Settle wrote nothing, no error). A
// broker or store error settles nothing for that name, the others go on, and the first error is the result's.
func (j *job) Run(ctx context.Context, _ contracts.Day, keys []contracts.ExpectedKey) contracts.JobResult {
	rows, err := j.due(ctx)
	if err != nil {
		return contracts.JobResult{Err: asTyped(err, contracts.Retryable)}
	}
	byKey := make(map[string]underlying.Row, len(rows))
	for _, r := range rows {
		byKey[r.Key] = r
	}
	var res contracts.JobResult
	for i, k := range keys {
		if i >= j.m.MaxNames {
			break
		}
		row, ok := byKey[k.SubjectKey]
		if !ok {
			continue // settled or changed since Plan: nothing to ask
		}
		res.Returned++
		regErr, err := j.resolve(ctx, row)
		if err != nil {
			if res.Err == nil {
				res.Err = asTyped(err, contracts.Retryable)
			}
			continue
		}
		res.Usable++ // settled, even when the registration below failed: the con_id stays
		if regErr != nil && res.Err == nil {
			res.Err = &typedError{contracts.Retryable, regErr.Error()}
		}
	}
	return res
}

// resolve asks for one name and settles the answer. After a Settle that wrote a con_id it registers the stock; that
// error is returned apart (regErr) because the settled con_id stands.
func (j *job) resolve(ctx context.Context, r underlying.Row) (regErr, err error) {
	exchange := r.Exchange
	if exchange == "" {
		exchange = "SMART"
	}
	secType, err := instrumentclass.SecTypeOfKind(r.Kind)
	if err != nil {
		return nil, fmt.Errorf("resolve %s: %w", r.Key, err)
	}
	got, err := j.b.ResolveContract(ctx, broker.Contract{
		SecType: secType, Symbol: r.Symbol, Exchange: exchange, Currency: r.Currency,
	})
	if err != nil {
		return nil, fmt.Errorf("resolve %s: %w", r.Key, err)
	}
	o := underlying.Outcome{Key: r.Key, AfterID: r.ID}
	switch {
	case !got.Listed:
		o.Reason = reason("not listed", got)
	case got.Contract.ConID <= 0:
		o.Reason = reason("ambiguous", got)
	default:
		o.ConID = got.Contract.ConID
	}
	// written false: the owner changed the name meanwhile; that is no error and nothing is retried.
	written, err := j.s.Settle(ctx, o)
	if err != nil {
		return nil, fmt.Errorf("settle %s: %w", r.Key, err)
	}
	if written && o.ConID > 0 {
		if err := j.register(ctx, r, o.ConID); err != nil {
			return fmt.Errorf("register %s: %w", r.Key, err), nil
		}
	}
	return nil, nil
}

func reason(what string, got broker.Resolved) string {
	if got.ErrorText == "" {
		return what
	}
	return what + ": " + got.ErrorText
}
