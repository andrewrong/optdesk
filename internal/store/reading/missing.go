package reading

import (
	"context"
	"fmt"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/readingkey"
)

var _ readingkey.MissingReadingLister = (*readingStore)(nil)

// selectMissingSQL takes the newest rev of every reading from $1 on (of two versions the higher wins) and keeps those
// whose newest rev is missing_input, whatever the name and the subject.
const selectMissingSQL = `SELECT name, subject_kind, subject, day, rev FROM (` +
	`SELECT DISTINCT ON (name, subject_kind, subject, day) name, subject_kind, subject, day, rev, state ` +
	`FROM readings.reading WHERE day >= $1 ` +
	`ORDER BY name, subject_kind, subject, day, version DESC, rev DESC) newest ` +
	`WHERE state = 'missing_input' ORDER BY day, name, subject_kind, subject`

// MissingReadings lists the newest rev of every reading whose state is missing_input on a day from since on.
func (s *readingStore) MissingReadings(ctx context.Context, since contracts.Day) ([]readingkey.MissingKey, error) {
	from, err := parseDay(since)
	if err != nil {
		return nil, err
	}
	out := []readingkey.MissingKey{}
	err = s.db.Select(ctx, selectMissingSQL, []any{from}, func(sc scanner) error {
		var m readingkey.MissingKey
		var day time.Time
		if err := sc.Scan(&m.Name, &m.SubjectKind, &m.Subject, &day, &m.Rev); err != nil {
			return err
		}
		m.Day = contracts.Day(day.Format(time.DateOnly))
		out = append(out, m)
		return nil
	})
	if err != nil {
		return nil, retryable(fmt.Errorf("reading: select missing: %w", err))
	}
	return out, nil
}
