package computefigures

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// scheduleTable is the [schedule] table of job.toml; offset and run_bound are Go durations.
type scheduleTable struct {
	Calendar         string `toml:"calendar"`
	Anchor           string `toml:"anchor"`
	Zone             string `toml:"zone"`
	Offset           string `toml:"offset"`
	RunBound         string `toml:"run_bound"`
	RestartSensitive bool   `toml:"restart_sensitive"`
}

// schedule is the checked table as plain values.
type schedule struct {
	calendar, anchor, zone string
	offset, runBound       time.Duration
	restartSensitive       bool
}

func scheduleOf(t scheduleTable) (schedule, error) {
	if t.Calendar == "" || t.Anchor == "" {
		return schedule{}, errors.New("computefigures: manifest: schedule needs calendar and anchor")
	}
	s := schedule{calendar: t.Calendar, anchor: t.Anchor, zone: t.Zone, restartSensitive: t.RestartSensitive}
	var err error
	if t.Offset != "" {
		if s.offset, err = time.ParseDuration(t.Offset); err != nil {
			return schedule{}, errors.New("computefigures: manifest: schedule.offset is not a duration")
		}
	}
	if t.RunBound != "" {
		if s.runBound, err = time.ParseDuration(t.RunBound); err != nil || s.runBound < 0 {
			return schedule{}, errors.New("computefigures: manifest: schedule.run_bound is not a duration")
		}
	}
	return s, nil
}

// Schedule is the slot of the manifest as plain values.
func (j *job) Schedule() (calendarID, anchor, zone string, offset time.Duration) {
	return j.sched.calendar, j.sched.anchor, j.sched.zone, j.sched.offset
}

// After is the ids of the jobs of the same day that compute_figures reads; iv_history stores the IBKR series the IV rank
// and percentile are computed from.
func (j *job) After() []string {
	if j.scope != nil && len(j.scope.after) > 0 {
		return slices.Clone(j.scope.after)
	}
	return []string{"iv_history", "option_eod", "option_eod_jp", "quote_snapshot"}
}

// Inputs gives the keys the figure of key reads: for each dataset of its [inputs] entry in job.toml, the key of the
// same subject. The reconciler ignores one the plan of the day does not have, and never runs key while one is
// unfillable or not marked yet.
func (j *job) Inputs(key contracts.ExpectedKey) []contracts.ExpectedKey {
	name, _, subj, ok := parseReadingKey(key)
	if !ok {
		return nil
	}
	var out []contracts.ExpectedKey
	for _, ds := range j.m.Inputs[name] {
		sub := subj
		if ds == tablePriceBar {
			// the bars of obs.price_bar are keyed by the producer's own scheme, not by the name of the underlying
			if j.barKey == nil {
				continue
			}
			sub = j.barKey(subj)
		}
		out = append(out, contracts.ExpectedKey{DatasetID: ds, SubjectKey: sub})
	}
	return out
}

// WithBarKeys tells a compute_figures job (or the valuation job that wraps one) the key under which the producer of
// obs.price_bar plans the bars of an underlying, so that the inputs it declares name planned keys. Without it the job
// declares no input on obs.price_bar. It returns j unchanged for a job of another type or a nil keyOf.
func WithBarKeys(j contracts.Job, keyOf func(symbol string) string) contracts.Job {
	if keyOf == nil {
		return j
	}
	switch v := j.(type) {
	case *job:
		cp := *v
		cp.barKey = keyOf
		return &cp
	case *valuationJob:
		cp := *v
		inner := *v.job
		inner.barKey = keyOf
		cp.job = &inner
		return &cp
	}
	return j
}

// RunBound is the longest time one run may take.
func (j *job) RunBound() time.Duration { return j.sched.runBound }

// RestartSensitive is true when a restart between the slot start and the window close must be avoided.
func (j *job) RestartSensitive() bool { return j.sched.restartSensitive }

// Postcondition is true when the key has an ok reading for the as-of day. A missing reading row is not done:
// its input may arrive later, and the next run then stores the recomputed figure as a new rev.
func (j *job) Postcondition(ctx context.Context, day, datasetID, subjectKey string) (bool, error) {
	if datasetID != datasetReadings {
		return false, fmt.Errorf("computefigures: unknown dataset %q", datasetID)
	}
	name, kind, subj, ok := parseKey(subjectKey)
	if !ok {
		return false, fmt.Errorf("computefigures: bad subject key %q", subjectKey)
	}
	d := dayValue(day)
	rows, err := j.stores.Readings.LatestReadings(ctx, name, kind, subj, d, d)
	if err != nil {
		return false, fmt.Errorf("computefigures: readings: %w", err)
	}
	for _, rec := range rows {
		if rec.State == "ok" {
			return true, nil
		}
	}
	return false, nil
}
