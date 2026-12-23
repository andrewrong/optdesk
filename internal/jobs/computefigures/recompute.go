package computefigures

import (
	"fmt"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// missingLookbackDays is how far back (calendar days) a run looks for readings of the same subject that are still
// missing_input. There is no limit in sessions: a reading stays a candidate for as long as it is missing and
// inside this span, which is longer than the daily data any of the figures keeps.
const missingLookbackDays = 366

// missingDays are the days before the as-of day whose newest reading of t is missing_input, oldest first.
func (r *runState) missingDays(t target) ([]contracts.Day, error) {
	from, to := shiftDay(r.day, -missingLookbackDays), shiftDay(r.day, -1)
	rows, err := r.j.stores.Readings.LatestReadings(r.ctx, t.rule.ID, t.subj.kind, t.subj.name, from, to)
	if err != nil {
		return nil, fmt.Errorf("computefigures: %s readings: %w", t.rule.ID, err)
	}
	var days []contracts.Day
	for _, rec := range rows {
		if rec.State == "missing_input" {
			days = append(days, dayOf(rec.Day))
		}
	}
	return days, nil
}

// recomputeMissing recomputes the reading of t for every earlier day on which it is still missing, with whatever
// inputs the stores hold now: an input that arrived after the day's own runs ended gives a new rev, and a day
// still without it stores nothing (an equal row is skipped). A throwaway state runs each day, so a day that is
// still missing does not make the as-of key a failure; a store error is the run's retryable error.
func (r *runState) recomputeMissing(t target, one func(sub *runState, t target)) {
	days, err := r.missingDays(t)
	if err != nil {
		r.catchupFail(err)
		return
	}
	for _, d := range days {
		if r.ctx.Err() != nil {
			r.catchupFail(r.ctx.Err())
			return
		}
		sub := &runState{j: r.j, ctx: r.ctx, day: d}
		one(sub, t)
		if sub.firstErr != nil {
			r.catchupFail(sub.firstErr)
		}
		r.noteRecovered(t, d)
	}
}

// noteRecovered records the key of t on day, a day its reading was missing_input before, when the reading is ok now.
// It reads under a context that outlives a cut run, whose stored reading is not selected again.
func (r *runState) noteRecovered(t target, day contracts.Day) {
	rows, err := r.j.stores.Readings.LatestReadings(r.kept, t.rule.ID, t.subj.kind, t.subj.name, day, day)
	if err != nil {
		r.catchupFail(fmt.Errorf("computefigures: %s readings: %w", t.rule.ID, err))
		return
	}
	if len(rows) == 1 && rows[0].State == "ok" {
		r.j.recovered.add(day, keyOf(t.rule.ID, t.subj.kind, t.subj.name))
	}
}
