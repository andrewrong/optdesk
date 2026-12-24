// Package masterfilings is the job that carries the 13F filings of the followed managers into the filing store.
package masterfilings

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/runner"
)

//go:embed job.toml
var manifestBytes []byte

const (
	filingDatasetID = "masters.filing"
	cikPrefix       = "cik:"
)

type window struct {
	Rule          string `toml:"rule"`
	LatenessHours int    `toml:"lateness_hours"`
	Calendar      string `toml:"calendar"`
}

type manifest struct {
	Version  int                  `toml:"version"`
	ID       string               `toml:"id"`
	Window   window               `toml:"window"`
	Schedule shared.ScheduleTable `toml:"schedule"`

	sched shared.Schedule
}

func parseManifest(data []byte) (manifest, error) {
	var m manifest
	if err := toml.Unmarshal(data, &m); err != nil {
		return manifest{}, fmt.Errorf("master_filings: manifest: %w", err)
	}
	if m.ID == "" {
		return manifest{}, errors.New("master_filings: manifest needs an id")
	}
	if m.Window.Rule != "after_close" {
		return manifest{}, errors.New("master_filings: manifest: window.rule must be after_close")
	}
	if m.Window.LatenessHours < 0 {
		return manifest{}, errors.New("master_filings: manifest: window.lateness_hours must be at least 0")
	}
	sched, err := shared.ParseSchedule("master_filings", m.Schedule)
	if err != nil {
		return manifest{}, err
	}
	m.sched = sched
	return m, nil
}

// subject is the expected key of a CIK: "cik:" and the CIK padded to ten digits.
func subject(cik string) string { return cikPrefix + fmt.Sprintf("%010s", cik) }

// ID is the job id of the manifest.
func (j *job) ID() string { return j.m.ID }

// Plan returns one key per CIK, sorted, and the hash of the plan.
func (j *job) Plan(_ context.Context, day contracts.Day) ([]contracts.ExpectedKey, string, error) {
	ids := make([]string, 0, len(j.links))
	for id := range j.links {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	keys := make([]contracts.ExpectedKey, 0, len(ids))
	for _, id := range ids {
		keys = append(keys, contracts.ExpectedKey{DatasetID: filingDatasetID, SubjectKey: id})
	}
	parts := append([]string{j.m.ID, fmt.Sprint(j.m.Version), string(day)}, ids...)
	sum := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return keys, hex.EncodeToString(sum[:]), nil
}

// Rules is the slot, the run bound, the restart rule and the window rule of the manifest.
func (j *job) Rules() runner.JobRules {
	r := j.m.sched.Rules()
	r.Window = &runner.WindowRule{CalendarID: j.m.Window.Calendar, CloseOffset: time.Duration(j.m.Window.LatenessHours) * time.Hour}
	return r
}
