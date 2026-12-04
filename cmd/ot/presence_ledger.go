package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/ops"
	"github.com/andrewrong/optdesk/internal/store/presence"
)

// presenceLedger is the ops ledger whose Present answers from package presence for every dataset that has a real
// table registered there: the run ledger's marks only name the keys to look at (the plan's keys and the keys a run
// marked), the real table decides whether each is present. A mark without a usable row is missing; a key with a row
// is present even when its run failed. A no_value mark (a capped empty answer) and the marks of a dataset with no
// registered table stay as the ledger has them.
type presenceLedger struct {
	store.OpsLedger
	pres *presence.Reader
}

// Present is the marks of day, with the registered datasets decided by their real tables.
func (p presenceLedger) Present(ctx context.Context, day contracts.Day) (map[contracts.ExpectedKey]store.PresentStatus, error) {
	marks, err := p.OpsLedger.Present(ctx, day)
	if err != nil {
		return nil, err
	}
	planned, _, err := p.Expected(ctx, day)
	if err != nil {
		return nil, err
	}
	candidates := map[contracts.ExpectedKey]bool{}
	for _, k := range planned {
		candidates[k] = true
	}
	for k := range marks {
		candidates[k] = true
	}
	out := map[contracts.ExpectedKey]store.PresentStatus{}
	for k, st := range marks {
		if !p.pres.Registered(k.DatasetID) || st == store.StatusNoValue {
			out[k] = st
		}
	}
	d := completeness.ObservationDay(day)
	rows := map[string][]presence.Row{}
	for k := range candidates {
		if !p.pres.Registered(k.DatasetID) {
			continue
		}
		rs, ok := rows[k.DatasetID]
		if !ok {
			if rs, err = p.pres.Range(ctx, k.DatasetID, "", d, d); err != nil {
				return nil, fmt.Errorf("present of %s on %s: %w", k.DatasetID, day, err)
			}
			rows[k.DatasetID] = rs
		}
		for _, r := range rs {
			if r.Subject == k.SubjectKey {
				out[k] = store.StatusPresent
				break
			}
		}
	}
	return out, nil
}

// openLedgerWithPresence opens the ops ledger of dsn and the presence reader beside it.
func openLedgerWithPresence(ctx context.Context, dsn string, open store.OpenLedgerFunc) (store.OpsLedger, error) {
	l, err := open(ctx, dsn)
	if err != nil {
		return nil, err
	}
	pr, err := presence.Open(ctx, dsn)
	if err != nil {
		return nil, errors.Join(err, l.Close())
	}
	return presenceLedgerCloser{presenceLedger{l, pr}}, nil
}

// presenceLedgerCloser closes the presence reader with the ledger and forwards CloseRunning, which the embedded
// interface would hide.
type presenceLedgerCloser struct{ presenceLedger }

func (c presenceLedgerCloser) Close() error {
	return errors.Join(c.OpsLedger.Close(), c.pres.Close())
}

// CloseRunning calls the inner ledger's when it is a store.RunCloser, else it is an error.
func (c presenceLedgerCloser) CloseRunning(ctx context.Context, now time.Time, reason string) (int, error) {
	r, ok := c.OpsLedger.(store.RunCloser)
	if !ok {
		return 0, errors.New("the ledger cannot close running runs")
	}
	return r.CloseRunning(ctx, now, reason)
}

// UnmarkPresent forwards to the inner ledger when it has the method, which the reconciler's repair at start looks for.
func (c presenceLedgerCloser) UnmarkPresent(ctx context.Context, day contracts.Day, key contracts.ExpectedKey) error {
	u, ok := c.OpsLedger.(interface {
		UnmarkPresent(context.Context, contracts.Day, contracts.ExpectedKey) error
	})
	if !ok {
		return errors.New("the ledger cannot unmark present keys")
	}
	return u.UnmarkPresent(ctx, day, key)
}

// openOpsLedger is the production opener of the ops ledger: ops.Open with presence deciding Present.
func openOpsLedger(ctx context.Context, dsn string) (store.OpsLedger, error) {
	return openLedgerWithPresence(ctx, dsn, ops.Open)
}

// withStatementAliases wraps a ledger opener so that the presence reader of the ledger it opens knows the statement
// aliases of the book: presence decides the statement_capture key from them. A book that cannot be loaded leaves the
// reader without aliases (the key is then never present, and the job is left out for the same reason).
func (a *app) withStatementAliases(open store.OpenLedgerFunc) store.OpenLedgerFunc {
	return func(ctx context.Context, dsn string) (store.OpsLedger, error) {
		l, err := open(ctx, dsn)
		if err != nil {
			return nil, err
		}
		pl, ok := l.(presenceLedgerCloser)
		if !ok {
			return l, nil
		}
		if book, err := a.loadBook(); err == nil {
			pl.pres.WithStatementAliases(statementAliases(book))
		}
		return l, nil
	}
}
