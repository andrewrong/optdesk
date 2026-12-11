package ivhistory

import (
	"errors"
	"slices"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
)

// WithMarket makes j, a job built by New, the instance of one market: it runs under m.ID on the calendar and offset
// of m and plans, asks and stores only the names m takes, so a Japanese instance collects the Japanese names after the
// Tokyo close and the first market takes the rest. It returns j.
func WithMarket(j contracts.Job, m shared.Market) (contracts.Job, error) {
	jb, ok := j.(*job)
	if !ok || m.ID == "" || m.Calendar == "" {
		return nil, errors.New("ivhistory: a market needs a job built by New, an id and a calendar")
	}
	jb.m.ID = m.ID
	jb.m.Schedule.Calendar, jb.m.Schedule.Offset = m.Calendar, m.Offset
	jb.names = slices.DeleteFunc(jb.names, func(n string) bool { return !m.Takes(jb.calOf[n]) })
	return jb, nil
}

// calendarOf is the session calendar of the market of an entry.
func calendarOf(market string) string {
	return instrumentclass.CalendarOfMarket(instrumentclass.Market(market))
}
