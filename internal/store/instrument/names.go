package instrument

import (
	"context"

	"github.com/andrewrong/optdesk/internal/store"
)

var _ store.OpenInstrumentNameFunc = OpenInstrumentNames

// namesSQL reads the page view; the role of the page reader has no right on the tables behind it.
const namesSQL = `SELECT instrument_id, instrument_type, name
FROM rd.instrument_r1
WHERE instrument_id = ANY($1)
ORDER BY instrument_id`

// instrumentNameStore is the store.InstrumentNameStore over a database seam.
type instrumentNameStore struct{ db database }

// OpenInstrumentNames connects to the database named by dsn (the line store.DSNEnvPages, role ot_ro_pages) and
// returns the name reader. It applies no migration.
func OpenInstrumentNames(ctx context.Context, dsn string) (store.InstrumentNameStore, error) {
	db, err := openDB(ctx, "instrument names", dsn)
	if err != nil {
		return nil, err
	}
	return &instrumentNameStore{db: db}, nil
}

// Close releases the connections.
func (s *instrumentNameStore) Close() error { return s.db.Close() }

// InstrumentNames returns the names of ids ordered by InstrumentID; an unknown id is absent. An empty ids makes no
// database call; more than 500 ids or an id of 0 is a Permanent error.
func (s *instrumentNameStore) InstrumentNames(ctx context.Context, ids []int64) ([]store.InstrumentName, error) {
	return selectNamed(ctx, s.db, "instrument names", "ids", "instrument id 0", namesSQL, maxTermsIDs, ids)
}
