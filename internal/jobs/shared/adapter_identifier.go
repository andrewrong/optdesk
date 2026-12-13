package shared

import (
	"context"
	"fmt"

	"github.com/andrewrong/optdesk/internal/sources"
)

// noIdentifier is the answer of an adapter that has no identifier row for a key: it matches sources.ErrNotServed and
// its text names the source and the key, so a caller can record why the key was not fetched.
func noIdentifier(source string, kind sources.SeriesKind, key string) error {
	return fmt.Errorf("no identifier for %s %q at %s: %w", kind, key, source, sources.ErrNotServed)
}

// Identifier is the identifier row of one key at a source: how that source spells the key. A source that
// has no identifier for a key is not asked for it.
type Identifier struct {
	Symbol   string
	Currency string
	SecType  string
	Exchange string
	ConID    int64
	// Unit is the unit of the stored series point of a series fetched from this source.
	Unit string
}

// IdentifierKey is the key of an identifier row.
type IdentifierKey struct {
	Kind sources.SeriesKind
	Key  string
}

// Identifiers looks up the identifier rows of one source.
type Identifiers interface {
	Lookup(kind sources.SeriesKind, key string) (Identifier, bool)
}

// SchemeBook reads the current identifier of a named instrument under one scheme of master.instrument_identifier.
type SchemeBook interface {
	// SchemeIdentifier returns the value valid now of the scheme for the instrument of the type and name; ok is false when
	// there is none.
	SchemeIdentifier(ctx context.Context, instrumentType, name, scheme string) (value string, ok bool, err error)
}

// IdentifierFunc is an Identifiers made of a function.
type IdentifierFunc func(kind sources.SeriesKind, key string) (Identifier, bool)

// Lookup calls f.
func (f IdentifierFunc) Lookup(kind sources.SeriesKind, key string) (Identifier, bool) {
	return f(kind, key)
}
