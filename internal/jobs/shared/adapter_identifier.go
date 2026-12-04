package shared

import "github.com/andrewrong/optdesk/internal/sources"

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

// IdentifierMap is a fixed set of identifier rows.
type IdentifierMap map[IdentifierKey]Identifier

// Lookup returns the row of the key, if any.
func (m IdentifierMap) Lookup(kind sources.SeriesKind, key string) (Identifier, bool) {
	id, ok := m[IdentifierKey{Kind: kind, Key: key}]
	return id, ok
}

// IdentifierFunc is an Identifiers made of a function.
type IdentifierFunc func(kind sources.SeriesKind, key string) (Identifier, bool)

// Lookup calls f.
func (f IdentifierFunc) Lookup(kind sources.SeriesKind, key string) (Identifier, bool) {
	return f(kind, key)
}
