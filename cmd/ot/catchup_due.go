package main

import (
	"context"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/data_health_page"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/sched"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
)

// dueHorizon is how long after its midnight UTC a day's start is surely past: no schedule starts later, so older
// days need no calendar read.
const dueHorizon = 72 * time.Hour

// The trial limits of a gap that stays open: after finished requests on repeatedAfter New York days, the next one
// waits repeatedWait from the newest.
const (
	repeatedAfter = 3
	repeatedWait  = 7 * 24 * time.Hour
)

// catchUpSchedule is what the pass reads to tell when a job starts on a day.
type catchUpSchedule struct {
	rules map[string]runner.JobRules // the scheduled jobs by id
	cal   clock.Calendar
}

// setSchedule gives the catch-up pass the jobs of the scheduler and its session calendar, so that it can tell when a
// job starts on a day.
func (h *consoleHost) setSchedule(jobs []contracts.Job, cal clock.Calendar) {
	s := &catchUpSchedule{rules: map[string]runner.JobRules{}, cal: cal}
	for _, j := range jobs {
		if r := runner.RulesOf(j); r.Scheduled {
			s.rules[j.ID()] = r
		}
	}
	h.mu.Lock()
	h.schedule = s
	h.mu.Unlock()
}

func (h *consoleHost) scheduleOf() *catchUpSchedule {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.schedule
}

// startsAfter reports whether job starts on day later than now. A job without a schedule, a day that is no session
// of its calendar and a day older than dueHorizon never do.
func (s *catchUpSchedule) startsAfter(ctx context.Context, job string, day contracts.Day, now time.Time) (bool, error) {
	if s == nil {
		return false, nil
	}
	r, ok := s.rules[job]
	if !ok {
		return false, nil
	}
	midnight, err := time.Parse(dayLayout, string(day))
	if err != nil {
		return false, err
	}
	if !now.Before(midnight.Add(dueHorizon)) {
		return false, nil
	}
	calID := r.Calendar
	if calID == "" {
		calID = calUS
	}
	slot := runner.Slot{JobID: job, CalendarID: calID, Anchor: r.Anchor, Zone: r.Zone, Offset: r.Offset}
	// A time slot of a zone east of UTC starts on the UTC date before its day, so the walk begins a day early.
	starts, err := sched.NextStarts(ctx, onlyDay{s.cal, day}, []runner.Slot{slot}, midnight.AddDate(0, 0, -1), 3)
	if err != nil {
		return false, err
	}
	return len(starts) > 0 && starts[0].At.After(now), nil
}

// onlyDay is a calendar in which no day but day is a session, so that the starts read from it are those of day.
type onlyDay struct {
	clock.Calendar
	day contracts.Day
}

func (c onlyDay) Session(ctx context.Context, id string, day contracts.Day) (clock.Session, error) {
	if day != c.day {
		return clock.Session{CalendarID: id, Day: day}, nil
	}
	return c.Calendar.Session(ctx, id, day)
}

// dropNotDue removes the gap cells of the days job has not started yet. When the calendar cannot tell, today's cell
// is removed and a warning is written, and the past days stay.
func (h *consoleHost) dropNotDue(ctx context.Context, cells []data_health_page.Cell, job string, today contracts.Day,
	n *catchUpCounts) []data_health_page.Cell {
	schedule := h.scheduleOf()
	gaps := gapSet(cells)
	out := cells[:0:0]
	for _, c := range cells {
		if gaps[c.Day] {
			later, err := schedule.startsAfter(ctx, job, c.Day, h.clk.Now())
			if err != nil && h.log != nil {
				h.log.Warn("catch-up start time unknown", "component", "ot", "job", job, "day", string(c.Day),
					"class", errorClass(err), "err", causeText(err))
			}
			if later || (err != nil && c.Day >= today) {
				n.skippedNotDue++
				continue
			}
		}
		out = append(out, c)
	}
	return out
}

// finished are the states of a request that ran to an answer; an interrupted or withdrawn one did not.
var finished = []jobrequest.State{jobrequest.StateDone, jobrequest.StateFailed, jobrequest.StateRefused}

// repeatedDays is the set of (job, day) whose requests finished on repeatedAfter or more New York days and whose
// newest one is less than repeatedWait old. A pass reads it only against days that are still a gap.
func repeatedDays(rows []jobrequest.Row, loc *time.Location, now time.Time) map[string]bool {
	days := map[string]map[string]bool{}
	newest := map[string]time.Time{}
	for _, r := range rows {
		if r.Request.Force {
			continue
		}
		if !slices.Contains(finished, r.State) {
			continue
		}
		id := r.Request.JobID + "|" + r.Request.Day
		if days[id] == nil {
			days[id] = map[string]bool{}
		}
		days[id][r.RequestedAt.In(loc).Format(dayLayout)] = true
		if r.RequestedAt.After(newest[id]) {
			newest[id] = r.RequestedAt
		}
	}
	out := map[string]bool{}
	for id, d := range days {
		if len(d) >= repeatedAfter && now.Before(newest[id].Add(repeatedWait)) {
			out[id] = true
		}
	}
	return out
}

// dropRepeated removes the gap cells of job that are waiting out repeatedWait.
func dropRepeated(cells []data_health_page.Cell, job string, repeated map[string]bool, n *catchUpCounts) []data_health_page.Cell {
	gaps := gapSet(cells)
	out := cells[:0:0]
	for _, c := range cells {
		if gaps[c.Day] && repeated[job+"|"+string(c.Day)] {
			n.skippedRepeated++
			continue
		}
		out = append(out, c)
	}
	return out
}
