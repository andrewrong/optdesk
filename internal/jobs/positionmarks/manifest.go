package positionmarks

import (
	_ "embed"
	"errors"

	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/pelletier/go-toml/v2"
)

// Rules is the one declaration of the job's rules: the slot of the manifest (calendar and offset of the market
// instance), the jobs of the same day it reads (account_capture, which runs after the US close only, so the
// instance of another market reads none), the run bound, the restart rule, and the run window of a day: from the
// session open to the slot start (close plus the offset) plus the run bound, so a run started at the slot can
// finish inside it; same shape as accountcapture.
func (j *job) Rules() runner.JobRules {
	r := j.m.sched.Rules()
	r.After = []string{"account_capture"}
	if j.scope != nil {
		r.Calendar, r.Offset = j.scope.Calendar, j.scope.Offset
		r.After = append([]string(nil), j.scope.After...)
	}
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
		return manifest{}, errors.New("positionmarks: manifest: not valid toml")
	}
	if m.ID == "" {
		return manifest{}, errors.New("positionmarks: manifest: id is required")
	}
	s, err := shared.ParseSchedule("positionmarks", m.Schedule)
	if err != nil {
		return manifest{}, err
	}
	m.sched = s
	return m, nil
}
