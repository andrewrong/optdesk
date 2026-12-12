package accountcapture

import (
	_ "embed"
	"errors"

	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/pelletier/go-toml/v2"
)

// Rules is the one declaration of the job's rules: the slot, the run bound and the restart rule of the manifest, and
// the run window of a day: from the session open to the slot start (close plus the schedule offset) plus the run
// bound, so the first run at close+offset lies inside it and a run in progress at the slot start can still finish.
func (j *job) Rules() runner.JobRules {
	r := j.m.sched.Rules()
	r.Window = &runner.WindowRule{CalendarID: r.Calendar, CloseOffset: r.Offset + r.RunBound}
	return r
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
