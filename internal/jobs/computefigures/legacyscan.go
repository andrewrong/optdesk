package computefigures

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/readingkey"
)

// legacyScan finds, from the database, every reading whose newest rev is missing_input from the n-th session before
// today on and runs its key again through the job's own key run, so an input that arrived after the old run ended gives a new rev.
// It runs once after a start (the first Run the reconciler gives the job); a scan that could not finish is tried
// again by the next Run. Idempotence is the selection: a reading that was recomputed is ok, and one whose inputs are
// still absent or unchanged is skipped by the store, so it gets no new rev and no retry.
type legacyScan struct {
	mu      sync.Mutex
	running bool
	done    bool
}

// legacySince is the first day the scan looks at: the n-th session of the job's calendar before today, n from job.toml.
// A calendar that lists fewer sessions gives its oldest one; one that lists none is an error.
func (j *job) legacySince(ctx context.Context) (contracts.Day, error) {
	n := j.m.LegacyScanSessions
	today := contracts.Day(j.clk.Now().UTC().Format(dayLayout))
	// three calendar days for each session cover the weekends and holidays in between
	days, err := j.stores.SessionDays.SessionDays(ctx, j.sched.calendar, shiftDay(today, -3*n), shiftDay(today, -1))
	if err != nil {
		return "", fmt.Errorf("computefigures: session days: %w", err)
	}
	var sessions []contracts.Day
	for _, d := range days {
		if d.IsSession {
			sessions = append(sessions, dayOf(d.SessionDay))
		}
	}
	if len(sessions) == 0 {
		return "", errors.New("computefigures: the calendar lists no recent session")
	}
	slices.Sort(sessions)
	return sessions[max(0, len(sessions)-n)], nil
}

// scan runs the scan unless it is done or another Run is in it. It never fails the Run: a failure is logged.
func (s *legacyScan) scan(ctx context.Context, j *job) {
	s.mu.Lock()
	if s.done || s.running {
		s.mu.Unlock()
		return
	}
	s.running = true
	s.mu.Unlock()
	done := j.scanLegacy(ctx)
	s.mu.Lock()
	s.running, s.done = false, done
	s.mu.Unlock()
}

// scanLegacy reports whether the scan finished (it did not when the store or the context failed).
func (j *job) scanLegacy(ctx context.Context) bool {
	lister, ok := j.stores.Readings.(readingkey.MissingReadingLister)
	if !ok {
		slog.Warn("computefigures: legacy missing_input scan skipped, the readings store cannot list them")
		return true
	}
	since, err := j.legacySince(ctx)
	if err != nil {
		slog.Warn("computefigures: legacy missing_input scan failed", "error", err.Error())
		return false
	}
	rows, err := lister.MissingReadings(ctx, since)
	if err != nil {
		slog.Warn("computefigures: legacy missing_input scan failed", "error", err.Error())
		return false
	}
	byDay := map[contracts.Day][]readingkey.MissingKey{}
	for _, m := range rows {
		byDay[m.Day] = append(byDay[m.Day], m)
	}
	days := make([]contracts.Day, 0, len(byDay))
	for d := range byDay {
		days = append(days, d)
	}
	slices.Sort(days)
	recomputed := 0
	for _, d := range days {
		n, ok := j.recomputeLegacyDay(ctx, d, byDay[d])
		recomputed += n
		if !ok {
			return false
		}
	}
	earliest, latest := "", ""
	if len(days) > 0 {
		earliest, latest = string(days[0]), string(days[len(days)-1])
	}
	slog.Info("computefigures: legacy missing_input scan", "since", string(since), "selected", len(rows),
		"recomputed", recomputed, "left", len(rows)-recomputed, "earliest", earliest, "latest", latest)
	return true
}

// recomputeLegacyDay runs the keys of one day and counts the readings that got a new rev. ok is false when the
// context ended or a store read failed.
func (j *job) recomputeLegacyDay(ctx context.Context, day contracts.Day, ms []readingkey.MissingKey) (recomputed int, ok bool) {
	keys := make([]contracts.ExpectedKey, 0, len(ms))
	for _, m := range ms {
		if _, known := j.rule[m.Name]; known && (j.takesMarketWide() || !j.marketWideKey(m.Name, m.SubjectKind, m.Subject)) {
			keys = append(keys, keyOf(m.Name, m.SubjectKind, m.Subject))
		}
	}
	// The result is not used: a key that is still missing or has no inputs on the day is no failure of the scan.
	j.runKeys(ctx, day, keys, false)
	// A cut run has stored some of the readings already, and an ok one is never selected again: every one is read
	// back, under a context that outlives the cut, before the scan gives up.
	rctx, ok := context.WithoutCancel(ctx), ctx.Err() == nil
	for _, m := range ms {
		rows, err := j.stores.Readings.LatestReadings(rctx, m.Name, m.SubjectKind, m.Subject, day, day)
		if err != nil {
			slog.Warn("computefigures: legacy missing_input scan failed", "day", string(day), "name", m.Name, "subject", m.Subject)
			ok = false
			continue
		}
		if len(rows) == 1 && rows[0].Rev > m.Rev {
			recomputed++
			if rows[0].State == "ok" {
				j.recovered.add(day, keyOf(m.Name, m.SubjectKind, m.Subject))
			}
		}
	}
	return recomputed, ok && ctx.Err() == nil
}
