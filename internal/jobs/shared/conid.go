package shared

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/store"
)

// ErrNotListed is returned when the broker does not list a contract or answers it without a con_id.
var ErrNotListed = errors.New("contract is not listed")

// ConIDBook reads and writes the ibkr_conid of a named instrument in master.instrument_identifier.
type ConIDBook interface {
	// ConID returns the ibkr_conid valid now of the instrument of the type and name; ok is false when there is none.
	ConID(ctx context.Context, instrumentType, name string) (conID int64, ok bool, err error)
	// RecordConID makes conID the valid ibkr_conid of the instrument of spec (type, name), creating the instrument
	// when it is absent, and returns the con id it replaced (0 when none).
	RecordConID(ctx context.Context, spec store.InstrumentSpec, conID int64) (previous int64, err error)
}

// ContractResolver looks one contract up at the broker.
type ContractResolver interface {
	ResolveContract(ctx context.Context, c broker.Contract) (broker.Resolved, error)
}

// ConIDFor returns the con_id of the instrument of spec: the one the book holds, else one broker lookup of c whose
// answer is written to the book. A nil book resolves through the broker every call.
func ConIDFor(ctx context.Context, book ConIDBook, b ContractResolver, spec store.InstrumentSpec, c broker.Contract) (int64, error) {
	if book != nil {
		id, ok, err := book.ConID(ctx, spec.Type, spec.Name)
		if err != nil {
			return 0, fmt.Errorf("read con_id of %s: %w", spec.Name, err)
		}
		if ok && id > 0 {
			return id, nil
		}
	}
	id, err := lookup(ctx, b, c)
	if err != nil {
		return 0, err
	}
	if book != nil {
		if _, err := book.RecordConID(ctx, spec, id); err != nil {
			return 0, fmt.Errorf("record con_id of %s: %w", spec.Name, err)
		}
	}
	return id, nil
}

// RecheckConID asks the broker for the con_id of c (its ConID field is ignored) and compares it with the book. A
// different id is logged as one WARN line and written; the same id writes nothing and logs nothing; an instrument
// with no stored id gets the answer written without a warning. A nil book does nothing.
func RecheckConID(ctx context.Context, log *slog.Logger, book ConIDBook, b ContractResolver, spec store.InstrumentSpec, c broker.Contract) error {
	if book == nil {
		return nil
	}
	c.ConID = 0
	id, err := lookup(ctx, b, c)
	if err != nil {
		return err
	}
	stored, ok, err := book.ConID(ctx, spec.Type, spec.Name)
	if err != nil {
		return fmt.Errorf("read con_id of %s: %w", spec.Name, err)
	}
	if ok && stored == id {
		return nil
	}
	if ok {
		log.Warn("ibkr con_id changed", "name", spec.Name, "type", spec.Type, "stored", stored, "ibkr", id)
	}
	if _, err := book.RecordConID(ctx, spec, id); err != nil {
		return fmt.Errorf("record con_id of %s: %w", spec.Name, err)
	}
	return nil
}

func lookup(ctx context.Context, b ContractResolver, c broker.Contract) (int64, error) {
	got, err := b.ResolveContract(ctx, c)
	if err != nil {
		return 0, err
	}
	if !got.Listed || got.Contract.ConID == 0 {
		return 0, ErrNotListed
	}
	return got.Contract.ConID, nil
}
