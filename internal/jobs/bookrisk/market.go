package bookrisk

import (
	"errors"
	"slices"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
)

// WithMarket makes j, a job built by New, the run of book_risk that follows the close of one market: it runs under
// m.ID on the calendar and offset of m, after the upstream jobs of m. The result stays one whole-book result: every
// instance loads the whole book and writes the same rows. The session days that age a mark are those of every
// market of m.Calendars, so a market that is closed on the day is not a missing input: its names keep the latest
// stored close, and the market that closes on the day has its close. It returns j.
func WithMarket(j contracts.Job, m shared.Market) (contracts.Job, error) {
	jb, ok := j.(*job)
	if !ok || m.ID == "" || m.Calendar == "" {
		return nil, errors.New("bookrisk: a market needs a job built by New, an id and a calendar")
	}
	jb.m.ID, jb.calendar, jb.offset = m.ID, m.Calendar, m.Offset
	jb.calendars, jb.after = slices.Clone(m.Calendars), slices.Clone(m.After)
	return jb, nil
}

// sessionCalendars are the calendars whose session days age a mark: those of the markets of the job, else the US one.
func (j *job) sessionCalendars() []string {
	if len(j.calendars) > 0 {
		return j.calendars
	}
	return []string{usCalendar()}
}
