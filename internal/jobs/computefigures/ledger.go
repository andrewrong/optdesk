package computefigures

import (
	"context"
	"fmt"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// The job keeps no record of what it has computed: the work ledger of its caller does. The caller puts the ledger on
// the context of a run, so that it reaches the job through every wrapper around it, also one built anew at each plan.

// LedgerAsk is what a run knows about one figure before it computes it.
type LedgerAsk struct {
	Day contracts.Day
	Key contracts.ExpectedKey
	// Hash is the hash of the inputs of the figure, Version the version of its formula.
	Hash    string
	Version int
	// Stored says the day has a reading of the figure, HasValue that the reading has a value.
	Stored, HasValue bool
	// Made says the stored reading was made from these inputs.
	Made bool
	// Asked says the run was asked for this key; false while the run looks back at earlier days.
	Asked bool
}

// InputLedger records which inputs each figure was computed from, and says which inputs are not to come. All funcs
// are required.
type InputLedger struct {
	// Judge says whether the figure is to be computed.
	Judge func(ctx context.Context, ask LedgerAsk) (compute bool, err error)
	// Computed records that the figure of ask was computed from its inputs.
	Computed func(ctx context.Context, ask LedgerAsk) error
	// ConfirmedNone says the input of day is confirmed to have no value. It stands in for the marks of
	// ComputeStores.Marks, which a run under a ledger does not read.
	ConfirmedNone func(ctx context.Context, day contracts.Day, input contracts.ExpectedKey) (bool, error)
}

type ledgerKey struct{}

// WithInputLedger returns a context under which Run computes only what l says and tells l what it computed.
func WithInputLedger(ctx context.Context, l InputLedger) context.Context {
	return context.WithValue(ctx, ledgerKey{}, l)
}

// ledgerOf is the ledger of the run; false when the caller has none.
func ledgerOf(ctx context.Context) (InputLedger, bool) {
	l, ok := ctx.Value(ledgerKey{}).(InputLedger)
	return l, ok
}

// noteComputed tells the ledger that the figure name of the subject was computed for day from the inputs of hash.
func noteComputed(ctx context.Context, day contracts.Day, name, kind, subj, hash string, version int) error {
	l, ok := ledgerOf(ctx)
	if !ok {
		return nil
	}
	err := l.Computed(ctx, LedgerAsk{Day: day, Key: keyOf(name, kind, subj), Hash: hash, Version: version})
	if err != nil {
		return fmt.Errorf("computefigures: work ledger: %w", err)
	}
	return nil
}
