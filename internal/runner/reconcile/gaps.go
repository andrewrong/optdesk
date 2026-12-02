package reconcile

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/observation"
)

// KeyState is what the store says about one key of a day under a dataset contract.
type KeyState string

// The states of a key under a contract.
const (
	// KeyFilled: the store holds a valid value; nothing is requested.
	KeyFilled KeyState = "filled"
	// KeyOpen: a gap that may be requested now (pending or overdue).
	KeyOpen KeyState = "open"
	// KeyAbandoned: a gap past its maximum publish lag with source_absent evidence; it is not requested.
	KeyAbandoned KeyState = "abandoned"
)

// GapReader answers from the store, never from the ledger's present marks, which keys of a day are filled or open
// (completeness.Gaps). A key that is not in the answer has no contract yet and keeps the ledger's answer.
type GapReader interface {
	KeyStates(ctx context.Context, day contracts.Day) (map[contracts.ExpectedKey]KeyState, error)
}

// gapReaders and attemptLedgers are side tables (the struct of the reconciler is at its line limit), like runLedgers.
var (
	gapReaders     sync.Map // *reconciler -> GapReader
	attemptLedgers sync.Map // *keyRunner -> observation.Ledger
)

// WithGapReader makes a reconciler or backfiller built by this package choose the keys to fill by the gaps in the
// store: the ledger's present marks no longer decide whether a key with a contract is filled. Any other value, and a
// nil reader, leave it unchanged.
func WithGapReader(r any, g GapReader) {
	if rec, ok := r.(*reconciler); ok && g != nil {
		gapReaders.Store(rec, g)
	}
}

// WithAttemptLedger makes a key runner built by this package write each run to the attempt ledger (attempts, backoff,
// last error): the new record of a run, which holds no completion mark.
func WithAttemptLedger(kr any, l observation.Ledger) {
	if k, ok := kr.(*keyRunner); ok && l != nil {
		attemptLedgers.Store(k, l)
	}
}

// applyGaps rewrites the ledger's marks of a day by the store: a filled key and an abandoned key (nothing to ask for)
// read as present, and an open key has no mark, whatever the ledger said.
func (r *reconciler) applyGaps(ctx context.Context, day contracts.Day, present map[contracts.ExpectedKey]store.PresentStatus) error {
	v, ok := gapReaders.Load(r)
	if !ok {
		return nil
	}
	states, err := v.(GapReader).KeyStates(ctx, day)
	if err != nil {
		return fmt.Errorf("read gaps of %s: %w", day, err)
	}
	for k, s := range states {
		switch s {
		case KeyFilled, KeyAbandoned:
			present[k] = store.StatusPresent
		case KeyOpen:
			delete(present, k)
		default:
			delete(present, k)
		}
	}
	return nil
}

// recordAttempt writes the finished run of a key to the attempt ledger. A write that fails is logged and never stops
// a run: the ledger is a record, the gap is the store's.
func (k *keyRunner) recordAttempt(ctx context.Context, day contracts.Day, key contracts.ExpectedKey, rec store.Run) {
	v, ok := attemptLedgers.Load(k)
	if !ok {
		return
	}
	ck := completeness.Key{Dataset: key.DatasetID, Subject: key.SubjectKey, Day: completeness.ObservationDay(day)}
	lastErr := rec.ErrorCode
	if lastErr == "" {
		lastErr = rec.ReasonCode
	}
	var next time.Time
	if err := v.(observation.Ledger).RecordAttempt(ctx, ck, rec.FinishedAt, next, lastErr, nil); err != nil {
		k.log.Warn("attempt ledger write failed", "dataset", key.DatasetID, "day", string(day))
	}
}

// ContractGaps is the GapReader over dataset contracts and the observation store.
type ContractGaps struct {
	Contracts []completeness.Contract
	Store     observation.Store
}

// KeyStates implements GapReader: for each contract, the keys it expects on day, each filled, open or abandoned by
// completeness.Gaps over the stored rows.
func (c ContractGaps) KeyStates(ctx context.Context, day contracts.Day) (map[contracts.ExpectedKey]KeyState, error) {
	d := completeness.ObservationDay(day)
	out := map[contracts.ExpectedKey]KeyState{}
	for _, ct := range c.Contracts {
		stored, err := c.Store.View(ctx, ct.Dataset, "", d, d)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", ct.Dataset, err)
		}
		for _, k := range completeness.ExpectedKeys(ct, d) {
			if k.Day == d {
				out[contracts.ExpectedKey{DatasetID: k.Dataset, SubjectKey: k.Subject}] = KeyFilled
			}
		}
		for _, g := range completeness.Gaps(ct, d, stored) {
			if g.Key.Day != d {
				continue
			}
			state := KeyOpen
			if !g.Requestable() {
				state = KeyAbandoned
			}
			out[contracts.ExpectedKey{DatasetID: g.Key.Dataset, SubjectKey: g.Key.Subject}] = state
		}
	}
	return out, nil
}

// presentOn is the marks of a day as the runner reads them: the ledger's, overridden by the store's gaps where a
// contract covers the key.
func (r *reconciler) presentOn(ctx context.Context, day contracts.Day) (map[contracts.ExpectedKey]store.PresentStatus, error) {
	present, err := r.ledger.Present(ctx, day)
	if err != nil {
		return nil, err
	}
	return present, r.applyGaps(ctx, day, present)
}
