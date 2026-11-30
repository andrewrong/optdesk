// Package shared holds code common to the job packages. It imports no sibling job package.
package shared

import (
	"errors"
	"time"

	// The zone database is embedded so that a zone name loads on every machine.
	_ "time/tzdata"
)

const (
	AnchorOpen  = "session_open"
	AnchorClose = "session_close"
	AnchorTime  = "time"
)

// ScheduleTable is the [schedule] table of job.toml. offset and run_bound are Go durations
// such as "-30m" or "7h30m". A manifest without the table has no schedule.
type ScheduleTable struct {
	Calendar         string `toml:"calendar"`
	Anchor           string `toml:"anchor"`
	Zone             string `toml:"zone"`
	Offset           string `toml:"offset"`
	RunBound         string `toml:"run_bound"`
	RestartSensitive bool   `toml:"restart_sensitive"`
}

// Schedule is the checked [schedule] table as plain values. The zero value is "no schedule".
type Schedule struct {
	calendar         string
	anchor           string
	zone             string
	offset           time.Duration
	runBound         time.Duration
	restartSensitive bool
}

func scheduleErr(job, key, why string) error {
	return errors.New(job + ": manifest: schedule." + key + " " + why)
}

// ParseSchedule checks the table. Errors are prefixed with the job name, name the key and never a value.
func ParseSchedule(job string, t ScheduleTable) (Schedule, error) {
	if t == (ScheduleTable{}) {
		return Schedule{}, nil
	}
	s := Schedule{calendar: t.Calendar, anchor: t.Anchor, zone: t.Zone, restartSensitive: t.RestartSensitive}
	if t.Calendar == "" {
		return Schedule{}, scheduleErr(job, "calendar", "is required")
	}
	if t.Offset != "" {
		d, err := time.ParseDuration(t.Offset)
		if err != nil {
			return Schedule{}, scheduleErr(job, "offset", "is not a duration")
		}
		s.offset = d
	}
	switch t.Anchor {
	case AnchorOpen, AnchorClose:
		if t.Zone != "" {
			return Schedule{}, scheduleErr(job, "zone", "must be empty for a session anchor")
		}
	case AnchorTime:
		if t.Zone == "" {
			return Schedule{}, scheduleErr(job, "zone", "is required for the time anchor")
		}
		if _, err := time.LoadLocation(t.Zone); err != nil {
			return Schedule{}, scheduleErr(job, "zone", "is unknown")
		}
		if s.offset < 0 || s.offset >= 24*time.Hour {
			return Schedule{}, scheduleErr(job, "offset", "must be inside one day for the time anchor")
		}
	default:
		return Schedule{}, scheduleErr(job, "anchor", "must be session_open, session_close or time")
	}
	if t.RunBound != "" {
		d, err := time.ParseDuration(t.RunBound)
		if err != nil {
			return Schedule{}, scheduleErr(job, "run_bound", "is not a duration")
		}
		if d < 0 {
			return Schedule{}, scheduleErr(job, "run_bound", "must not be negative")
		}
		s.runBound = d
	}
	return s, nil
}

// Schedule returns the slot as plain values; the scheduler turns it into start instants.
func (s Schedule) Schedule() (calendarID, anchor, zone string, offset time.Duration) {
	return s.calendar, s.anchor, s.zone, s.offset
}

// RunBound is the longest time one run may take; 0 when the table gives none.
func (s Schedule) RunBound() time.Duration { return s.runBound }

// RestartSensitive is true when a restart between the slot start and the window close must be avoided.
func (s Schedule) RestartSensitive() bool { return s.restartSensitive }
