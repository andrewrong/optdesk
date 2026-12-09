package dividendcapture

import (
	"errors"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
)

// WithMarket makes j, a job built by New, the instance of one market: it runs under m.ID, on the calendar, zone and
// offset of m, and plans, fetches and writes only the watch entries of the markets m takes, so it asks the broker for no name of
// another market and writes no row for one. It returns j.
func WithMarket(j contracts.Job, m shared.Market) (contracts.Job, error) {
	jb, ok := j.(*job)
	if !ok || m.ID == "" || m.Calendar == "" {
		return nil, errors.New("dividendcapture: a market needs a job built by New, an id and a calendar")
	}
	loc, err := time.LoadLocation(m.Zone)
	if err != nil {
		return nil, errors.New("dividendcapture: the zone of the market is unknown")
	}
	jb.m.ID = m.ID
	jb.m.Schedule.Calendar, jb.m.Schedule.Zone = m.Calendar, m.Zone
	jb.offset, jb.loc = m.Offset, loc
	entries := jb.entries[:0:0]
	for _, e := range jb.entries {
		if m.Takes(instrumentclass.CalendarOfMarket(instrumentclass.Market(e.Market))) {
			entries = append(entries, e)
		}
	}
	jb.entries = entries
	return jb, nil
}
