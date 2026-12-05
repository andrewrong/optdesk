package instrument

import (
	"context"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/openquote"
)

var _ openquote.OpenCaptureExclusionFunc = OpenCaptureExclusion

// exclusionsSQL reads every row of master.option_capture_exclusion; ot_ro_pages reads it through rd.option_capture_exclusion_r1 (0086).
const exclusionsSQL = `SELECT instrument_id, to_char(from_session_day, 'YYYY-MM-DD'), reason
FROM rd.option_capture_exclusion_r1
ORDER BY instrument_id, from_session_day`

type exclusionStore struct{ db database }

// OpenCaptureExclusion connects to the database named by dsn (the line store.DSNEnvPages, role ot_ro_pages) and
// returns the reader of the capture exclusions. It applies no migration.
func OpenCaptureExclusion(ctx context.Context, dsn string) (openquote.CaptureExclusionStore, error) {
	db, err := openDB(ctx, "capture exclusion", dsn)
	if err != nil {
		return nil, err
	}
	return &exclusionStore{db: db}, nil
}

// Close releases the connections.
func (s *exclusionStore) Close() error { return s.db.Close() }

// CaptureExclusions returns every row, ordered by instrument and from_session_day.
func (s *exclusionStore) CaptureExclusions(ctx context.Context) ([]openquote.CaptureExclusion, error) {
	var out []openquote.CaptureExclusion
	err := s.db.Select(ctx, exclusionsSQL, nil, func(r scanner) error {
		var e openquote.CaptureExclusion
		var day string
		if err := r.Scan(&e.InstrumentID, &day, &e.Reason); err != nil {
			return err
		}
		if _, err := time.Parse(time.DateOnly, day); err != nil {
			return permanent(err)
		}
		e.FromSessionDay = contracts.Day(day)
		out = append(out, e)
		return nil
	})
	if err != nil {
		return nil, asTyped(err, "capture exclusions")
	}
	return out, nil
}
