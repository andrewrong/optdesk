package instrument

import (
	"context"
)

// SourceIdentifier is one current identifier row of an instrument, by instrument type and name.
type SourceIdentifier struct {
	Type, Name, Scheme, Value string
}

// sourceIdentifiersSQL reads the identifiers valid now that name a key at a data source, of every instrument that
// is not an option.
const sourceIdentifiersSQL = `SELECT i.instrument_type, i.name, d.scheme, d.value
FROM master.instrument i
JOIN master.instrument_identifier d ON d.instrument_id = i.instrument_id AND d.valid_to IS NULL
WHERE i.instrument_type <> 'option' AND d.scheme IN ('ibkr_conid', 'sym_fred', 'sym_yfinance')
ORDER BY i.instrument_type, i.name, d.scheme, d.value`

// SourceIdentifiers reads the identifiers of the instruments at each source.
type SourceIdentifiers struct{ db database }

// OpenSourceIdentifiers connects to the database named by dsn (the pages line, role ot_ro_pages) and returns the
// reader. It applies no migration.
func OpenSourceIdentifiers(ctx context.Context, dsn string) (*SourceIdentifiers, error) {
	db, err := openDB(ctx, "source identifiers", dsn)
	if err != nil {
		return nil, err
	}
	return &SourceIdentifiers{db: db}, nil
}

// Close releases the connections.
func (s *SourceIdentifiers) Close() error { return s.db.Close() }

// List returns the source identifiers valid now, ordered by type, name and scheme.
func (s *SourceIdentifiers) List(ctx context.Context) ([]SourceIdentifier, error) {
	var out []SourceIdentifier
	err := s.db.Select(ctx, sourceIdentifiersSQL, nil, func(r scanner) error {
		var in SourceIdentifier
		if err := r.Scan(&in.Type, &in.Name, &in.Scheme, &in.Value); err != nil {
			return err
		}
		out = append(out, in)
		return nil
	})
	if err != nil {
		return nil, asTyped(err, "source identifiers")
	}
	return out, nil
}
