package shared

import (
	"slices"
	"time"
)

// Market is one market instance of a job: the id it runs under, the session calendar and zone its slot follows, and the
// offset of the slot from the anchor of the job. A job built for a market plans only the subjects of that market.
// Which markets a job has is the wiring's declaration; the job code never names a market.
type Market struct {
	// ID is the job id of the instance: the base id for the first market (so history and gaps stay attached), the base
	// id with a suffix for the others.
	ID string
	// Calendar is the session calendar of the market (a MIC such as XNYS).
	Calendar string
	// Zone is the zone name of the market, for a time anchor and for the pages.
	Zone string
	// Offset is the offset of the slot from its anchor.
	Offset time.Duration
	// Calendars are the calendars of every instance of the job.
	Calendars []string
	// After are the ids of the jobs whose output the instance reads. Each job says what an empty list means for it:
	// its own default or no upstream.
	After []string
	// Rest is true for the instance that also takes the subjects whose calendar no instance has.
	Rest bool
}

// Takes reports whether the instance plans a subject of calendar: its own calendar, or, for the instance that takes
// the rest, a calendar no instance has (an empty one included).
func (m Market) Takes(calendar string) bool {
	if calendar == m.Calendar {
		return true
	}
	return m.Rest && !slices.Contains(m.Calendars, calendar)
}
