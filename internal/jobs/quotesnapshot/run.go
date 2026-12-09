package quotesnapshot

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/store"
)

var _ NewQuoteSnapshotFunc = New

type job struct {
	m   manifest
	b   broker.Broker
	res store.InstrumentResolver
	w   store.QuoteSnapshotWriter
	clk clock.Clock

	cal         string
	open, close time.Duration
}

// reasonMissedWindow is the reason of a run whose slot was skipped because its window had passed.
const reasonMissedWindow = "missed_window"

type typedError struct {
	kind   contracts.ErrorKind
	err    error
	reason string
}

// ReasonCode is the reason the runner records on the run; empty when the error names none.
func (e *typedError) ReasonCode() string { return e.reason }

func (e *typedError) Error() string             { return e.err.Error() }
func (e *typedError) Unwrap() error             { return e.err }
func (e *typedError) Kind() contracts.ErrorKind { return e.kind }

// asTyped returns err unchanged when it is a TypedError, else wraps it with kind.
func asTyped(err error, kind contracts.ErrorKind) contracts.TypedError {
	if te, ok := errors.AsType[contracts.TypedError](err); ok {
		return te
	}
	return &typedError{kind: kind, err: err}
}

func fail(kind contracts.ErrorKind, text string) contracts.TypedError {
	return &typedError{kind: kind, err: errors.New(text)}
}

// New builds the quote_snapshot job from the embedded job.toml.
func New(b broker.Broker, res store.InstrumentResolver, w store.QuoteSnapshotWriter, clk clock.Clock) (contracts.Job, error) {
	if b == nil || res == nil || w == nil || clk == nil {
		return nil, errors.New("quotesnapshot: broker, resolver, writer and clock are required")
	}
	return build(manifestBytes, b, res, w, clk)
}

func build(data []byte, b broker.Broker, res store.InstrumentResolver, w store.QuoteSnapshotWriter, clk clock.Clock) (*job, error) {
	m, err := parseManifest(data)
	if err != nil {
		return nil, err
	}
	cal, open, closeOff, err := windowOf(m)
	if err != nil {
		return nil, err
	}
	return &job{m: m, b: b, res: res, w: w, clk: clk, cal: cal, open: open, close: closeOff}, nil
}

// ID is the job id of the manifest.
func (j *job) ID() string { return j.m.ID }

// captureID is the deterministic capture id of one key.
func captureID(day contracts.Day, subject string) jobs.CaptureID {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(string(day)+"|"+datasetID+"|"+subject))
}

// Run collects the keys of keys whose slot is in its window and stops at the first error. A key whose slot
// has not come is left out without a broker call, so it stays missing for its own time. A key whose window is
// over, or of an earlier day, is left out too and answers no_value when no other key was collected.
func (j *job) Run(ctx context.Context, day contracts.Day, keys []contracts.ExpectedKey) contracts.JobResult {
	var total contracts.JobResult
	var passed contracts.TypedError
	for _, k := range keys {
		due, late, err := j.dueState(day, k.SubjectKey)
		if err != nil {
			return contracts.JobResult{Err: err}
		}
		if late != nil && passed == nil {
			passed = late
		}
		if !due {
			continue
		}
		r := j.runSlot(ctx, day, k.SubjectKey)
		total.Returned += r.Returned
		total.Usable += r.Usable
		if r.Err != nil {
			total.Err = r.Err
			return total
		}
	}
	if total.Returned == 0 && passed != nil {
		total.Err = passed
	}
	return total
}

// dueState tells whether the slot of the key of day is inside [slot, slot+grace] on the clock; late is a
// no_value error when the window is over.
func (j *job) dueState(day contracts.Day, slot string) (due bool, late, err contracts.TypedError) {
	at, ok := j.m.slotAt(string(day), slot)
	if !ok {
		return false, nil, fail(contracts.Permanent, fmt.Sprintf("bad key %q of day %q", slot, day))
	}
	now := j.clk.Now()
	if now.Before(at) {
		return false, nil, nil
	}
	if now.After(at.Add(j.m.grace())) {
		return false, &typedError{
			kind: contracts.NoValue, err: fmt.Errorf("slot %s of %s is over", slot, day), reason: reasonMissedWindow,
		}, nil
	}
	return true, nil, nil
}

func (j *job) runSlot(ctx context.Context, day contracts.Day, slot string) contracts.JobResult {
	sessionDay, err := time.Parse(time.DateOnly, string(day))
	if err != nil {
		return contracts.JobResult{Err: fail(contracts.Permanent, fmt.Sprintf("bad day %q", day))}
	}
	capture := captureID(day, slot).String()
	start := j.clk.Now()
	var res contracts.JobResult
	ins := j.m.Instruments
	for from := 0; from < len(ins); from += j.m.chunk() {
		if j.clk.Now().Sub(start) >= j.m.budget() {
			res.Err = fail(contracts.Retryable, "budget spent")
			return res
		}
		chunk := ins[from:min(from+j.m.chunk(), len(ins))]
		rows, err := j.collect(ctx, chunk, sessionDay, slot, capture)
		if err != nil {
			res.Err = err
			return res
		}
		if err := j.w.InsertQuoteSnapshots(ctx, rows); err != nil {
			res.Usable = 0
			res.Err = asTyped(err, contracts.Retryable)
			return res
		}
		res.Returned += len(rows)
		for _, r := range rows {
			if r.Status == statusOK {
				res.Usable++
			}
		}
	}
	if res.Usable == 0 {
		res.Err = fail(contracts.NoValue, "no quote")
	}
	return res
}

// collect resolves the ids of a chunk, asks the broker once and maps the answers to rows.
func (j *job) collect(ctx context.Context, chunk []instrument, day time.Time, slot, capture string) ([]contracts.QuoteSnapshot, contracts.TypedError) {
	ids := make([]int64, len(chunk))
	cs := make([]broker.Contract, len(chunk))
	for i, in := range chunk {
		id, err := j.res.ResolveInstrument(ctx,
			store.Identifier{Scheme: "ibkr_conid", Value: strconv.FormatInt(in.ConID, 10)}, specOf(in), nil)
		if err != nil {
			return nil, asTyped(err, contracts.Retryable)
		}
		ids[i] = id
		cs[i] = broker.Contract{SecType: in.SecType, Symbol: in.Symbol, Exchange: in.Exchange, Currency: in.Currency, ConID: in.ConID}
	}
	qs, err := j.b.Snapshot(ctx, broker.KindSnapshot, cs)
	if err != nil {
		return nil, asTyped(err, contracts.Retryable)
	}
	if len(qs) != len(cs) {
		return nil, fail(contracts.Permanent, fmt.Sprintf("snapshot answered %d quotes for %d contracts", len(qs), len(cs)))
	}
	rows := make([]contracts.QuoteSnapshot, len(qs))
	for i, q := range qs {
		rows[i] = mapQuote(q, day, slot, capture, chunk[i].Currency, ids[i])
	}
	return rows, nil
}

func specOf(in instrument) store.InstrumentSpec {
	typ := string(instrumentclass.KindStock)
	if k, err := instrumentclass.KindOfSecType(in.SecType); err == nil {
		typ = string(k)
	}
	return store.InstrumentSpec{
		Type: typ, Name: in.Symbol, Currency: in.Currency, MIC: in.MIC, CalendarID: in.CalendarID,
		Status: "active", PriceIncrement: in.PriceIncrement, LotSize: in.LotSize,
	}
}
