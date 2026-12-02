package accountcapture

import (
	_ "embed"
	"errors"
	"time"

	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/pelletier/go-toml/v2"
)

// Schedule is the slot of the manifest as plain values; the scheduler turns it into start instants.
func (j *job) Schedule() (calendarID, anchor, zone string, offset time.Duration) {
	return j.m.sched.Schedule()
}

// RunBound is the longest time one run may take; 0 when the table gives none.
func (j *job) RunBound() time.Duration { return j.m.sched.RunBound() }

// RestartSensitive is true when a restart between the slot start and the window close must be avoided.
func (j *job) RestartSensitive() bool { return j.m.sched.RestartSensitive() }

// Window is the run window of a day: from the session open to the slot start (close plus the schedule
// offset) plus the run bound, so the first run at close+offset lies inside it and a run in progress at
// the slot start can still finish.
func (j *job) Window() (calendarID string, openOffset, closeOffset time.Duration) {
	cal, _, _, offset := j.m.sched.Schedule()
	return cal, 0, offset + j.m.sched.RunBound()
}

// manifest is job.toml.
type manifest struct {
	Version  int                  `toml:"version"`
	ID       string               `toml:"id"`
	Schedule shared.ScheduleTable `toml:"schedule"`

	sched shared.Schedule
}

//go:embed job.toml
var manifestBytes []byte

func parseManifest(data []byte) (manifest, error) {
	var m manifest
	if err := toml.Unmarshal(data, &m); err != nil {
		return manifest{}, errors.New("accountcapture: manifest: not valid toml")
	}
	if m.ID == "" {
		return manifest{}, errors.New("accountcapture: manifest: id is required")
	}
	s, err := shared.ParseSchedule("accountcapture", m.Schedule)
	if err != nil {
		return manifest{}, err
	}
	m.sched = s
	return m, nil
}
