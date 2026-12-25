package computefigures

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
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

// Rules is the one declaration of the slot, the upstream jobs, the run bound and the restart rule of the job.
// After is the ids of the jobs of the same day that compute_figures reads; iv_history stores the IBKR series the IV rank
// and percentile are computed from.
func (j *job) Rules() runner.JobRules {
	after := []string{"iv_history", "option_eod", "option_eod_jp", "quote_snapshot"}
	if j.scope != nil && len(j.scope.after) > 0 {
		after = slices.Clone(j.scope.after)
	}
	return runner.JobRules{Scheduled: true, Calendar: j.sched.calendar, Anchor: j.sched.anchor, Zone: j.sched.zone,
		Offset: j.sched.offset, After: after, RunBound: j.sched.runBound, RestartSensitive: j.sched.restartSensitive}
}

// Inputs gives the keys the figure of key reads, as its family in job.toml declares them. The reconciler ignores one
// the plan of the day does not have, and never runs key while one is unfillable or not marked yet.
func (j *job) Inputs(key contracts.ExpectedKey) []contracts.ExpectedKey {
	name, _, subj, ok := parseReadingKey(key)
	if !ok {
		return nil
	}
	return j.planned(j.declared(name, subj))
}

// Gates are the inputs without which the figure of key is not run.
func (j *job) Gates(key contracts.ExpectedKey) []contracts.ExpectedKey {
	name, _, subj, ok := parseReadingKey(key)
	if !ok {
		return nil
	}
	f := j.family(name)
	gates := slices.DeleteFunc(slices.Clone(f.Inputs), func(in inputSpec) bool { return !slices.Contains(f.Gates, in.Dataset) })
	return j.planned(j.keysOf(gates, name, subj))
}

// planned drops the inputs no producer plans: the bars of obs.price_bar are keyed by the producer's own scheme, which
// only WithBarKeys tells.
func (j *job) planned(inputs []contracts.ExpectedKey) []contracts.ExpectedKey {
	if j.barKey != nil {
		return inputs
	}
	return slices.DeleteFunc(inputs, func(k contracts.ExpectedKey) bool { return k.DatasetID == tablePriceBar })
}

// Inputs of a valuation figure are the facts of the issuer of its company, not of the symbol.
func (v *valuationJob) Inputs(key contracts.ExpectedKey) []contracts.ExpectedKey {
	name, _, subj, ok := parseReadingKey(key)
	if !ok || !valuationIsKey(key) {
		return v.job.Inputs(key)
	}
	e, known := v.valuationEntries()[subj]
	if !known {
		return nil
	}
	return v.declared(name, e.Issuer)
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
