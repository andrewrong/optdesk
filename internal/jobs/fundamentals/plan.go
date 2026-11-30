// Package fundamentals is the job that carries the SEC facts of the watch list into the fact store.
package fundamentals

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/pelletier/go-toml/v2"
)

//go:embed job.toml
var manifestBytes []byte

const (
	factDatasetID = "obs.fundamental_fact"
)

type window struct {
	Rule          string `toml:"rule"`
	LatenessHours int    `toml:"lateness_hours"`
	Calendar      string `toml:"calendar"`
}

type manifest struct {
	Version int    `toml:"version"`
	ID      string `toml:"id"`
	// LookbackDays is how many days back the filing days are fetched.
	LookbackDays int                  `toml:"lookback_days"`
	Window       window               `toml:"window"`
	Schedule     shared.ScheduleTable `toml:"schedule"`

	sched shared.Schedule
}

func parseManifest(data []byte) (manifest, error) {
	var m manifest
	if err := toml.Unmarshal(data, &m); err != nil {
		return manifest{}, fmt.Errorf("fundamentals: manifest: %w", err)
	}
	if m.ID == "" {
		return manifest{}, errors.New("fundamentals: manifest needs an id")
	}
	if m.LookbackDays < 1 || m.LookbackDays > 31 {
		return manifest{}, fmt.Errorf("fundamentals: lookback_days %d is outside 1..31", m.LookbackDays)
	}
	if m.Window.Rule != "after_close" {
		return manifest{}, errors.New("fundamentals: manifest: window.rule must be after_close")
	}
	if m.Window.LatenessHours < 0 {
		return manifest{}, errors.New("fundamentals: manifest: window.lateness_hours must be at least 0")
	}
	sched, err := shared.ParseSchedule("fundamentals", m.Schedule)
	if err != nil {
		return manifest{}, err
	}
	m.sched = sched
	return m, nil
}

// plan builds the keys of day, one per issuer (sorted, as given), and the plan hash.
func (m manifest) plan(day contracts.Day, issuers []string) ([]contracts.ExpectedKey, string) {
	ids := append([]string(nil), issuers...)
	sort.Strings(ids)
	keys := make([]contracts.ExpectedKey, 0, len(ids))
	for _, id := range ids {
		keys = append(keys, contracts.ExpectedKey{DatasetID: factDatasetID, SubjectKey: id})
	}
	parts := append([]string{m.ID, fmt.Sprint(m.Version), string(day), fmt.Sprint(m.LookbackDays)}, ids...)
	sum := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return keys, hex.EncodeToString(sum[:])
}

// Plan returns the keys expected for day and the hash of the plan.
func (j *job) Plan(_ context.Context, day contracts.Day) ([]contracts.ExpectedKey, string, error) {
	keys, hash := j.m.plan(day, j.issuers)
	return keys, hash, nil
}

// Window is the window rule of the manifest as plain values; the rule is carried, not applied.
func (j *job) Window() (calendarID string, openOffset, closeOffset time.Duration) {
	return j.m.Window.Calendar, 0, time.Duration(j.m.Window.LatenessHours) * time.Hour
}

// Schedule is the slot of the manifest as plain values; the scheduler turns it into start instants.
func (j *job) Schedule() (calendarID, anchor, zone string, offset time.Duration) {
	return j.m.sched.Schedule()
}

// RunBound is the longest time one run may take; 0 when the table gives none.
func (j *job) RunBound() time.Duration { return j.m.sched.RunBound() }

// RestartSensitive is true when a restart between the slot start and the window close must be avoided.
func (j *job) RestartSensitive() bool { return j.m.sched.RestartSensitive() }
