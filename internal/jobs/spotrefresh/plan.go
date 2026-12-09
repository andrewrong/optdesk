package spotrefresh

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// slots are the refresh instants of day: one every interval from the session open of the calendar while the session
// lasts, leaving out the lunch break of the market, and one close round close_delay_minutes after the close. A day
// that is not a session has none.
func (j *job) slots(ctx context.Context, day contracts.Day) ([]time.Time, error) {
	s, err := j.d.Calendar.Session(ctx, j.mk.Calendar, day)
	if err != nil {
		return nil, fmt.Errorf("spotrefresh: calendar %s: %w", j.mk.Calendar, err)
	}
	if !s.IsSession {
		return nil, nil
	}
	var out []time.Time
	for at := s.OpenAt; at.Before(s.CloseAt); at = at.Add(j.interval()) {
		if !j.atLunch(at) {
			out = append(out, at)
		}
	}
	return append(out, s.CloseAt.Add(time.Duration(j.m.CloseDelayMinutes)*time.Minute)), nil
}

// atLunch is whether the instant falls inside the lunch break of the market, on the wall clock of its zone.
func (j *job) atLunch(at time.Time) bool {
	if !j.mk.hasLunchBrk {
		return false
	}
	l := at.In(j.mk.loc)
	off := time.Duration(l.Hour())*time.Hour + time.Duration(l.Minute())*time.Minute
	return off >= j.mk.lunchFrom && off < j.mk.lunchTo
}

// Plan returns one key per refresh slot of day and a hash of the plan; the key falls due at its slot (KeyDueAt).
func (j *job) Plan(ctx context.Context, day contracts.Day) ([]contracts.ExpectedKey, string, error) {
	slots, err := j.slots(ctx, day)
	if err != nil {
		return nil, "", asTyped(err, contracts.Retryable)
	}
	keys := make([]contracts.ExpectedKey, len(slots))
	for i, at := range slots {
		keys[i] = contracts.ExpectedKey{DatasetID: DatasetID, SubjectKey: j.subject(at)}
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\n%d\n%s\n%d\n%d", j.ID(), j.m.Version, day, j.m.IntervalMinutes, len(slots))))
	return keys, hex.EncodeToString(sum[:]), nil
}
