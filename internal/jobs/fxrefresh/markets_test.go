package fxrefresh

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/sched"
	"github.com/andrewrong/optdesk/internal/store/completeness"
)

// The fx jobs follow the union of the listed market calendars: XNYS and XTKS here. 2026-11-25 is a day of both
// markets, 2026-11-26 (Thanksgiving) one of Tokyo only.

type sessionTimes struct{ open, close time.Time }

// fakeCal answers the sessions of its calendars by id and day; a day it lacks is no session.
type fakeCal map[string]map[contracts.Day]sessionTimes

func (c fakeCal) Session(_ context.Context, id string, day contracts.Day) (clock.Session, error) {
	s, ok := c[id][day]
	return clock.Session{CalendarID: id, Day: day, IsSession: ok, OpenAt: s.open, CloseAt: s.close}, nil
}

func (c fakeCal) NextSession(ctx context.Context, id string, day contracts.Day) (clock.Session, error) {
	t, _ := time.Parse(dayLayout, string(day))
	for range 10 {
		t = t.AddDate(0, 0, 1)
		if s, _ := c.Session(ctx, id, contracts.Day(t.Format(dayLayout))); s.IsSession {
			return s, nil
		}
	}
	return clock.Session{}, nil
}

func utc(day string, h, m int) time.Time {
	d, _ := time.Parse(dayLayout, day)
	return d.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute)
}

func marketCal() fakeCal {
	return fakeCal{
		"XNYS": {
			"2026-11-25": {utc("2026-11-25", 14, 30), utc("2026-11-25", 21, 0)},
			"2026-11-27": {utc("2026-11-27", 14, 30), utc("2026-11-27", 18, 0)},
		},
		"XTKS": {
			"2026-11-25": {utc("2026-11-25", 0, 0), utc("2026-11-25", 6, 30)},
			"2026-11-26": {utc("2026-11-26", 0, 0), utc("2026-11-26", 6, 30)},
		},
	}
}

var marketIDs = []string{"XNYS", "XTKS"}

func slotOfJob(t *testing.T, j contracts.Job) runner.Slot {
	t.Helper()
	cal, anchor, zone, off := j.(runner.Scheduled).Schedule()
	s := runner.Slot{JobID: j.ID(), CalendarID: cal, Anchor: anchor, Zone: zone, Offset: off}
	if r, ok := j.(runner.Repeated); ok {
		s.Every, s.Span = r.Repeat()
	}
	return s
}

// covers: A3
func TestFxDailyOnUsHolidayJpOpen(t *testing.T) {
	t.Parallel()
	cal := marketCal()
	j, err := New(&fakeBroker{}, &fakeHistory{}, &memFx{}, &memFx{}, fixedClock{})
	if err != nil {
		t.Fatal(err)
	}
	if j, err = WithCalendars(j, cal, marketIDs); err != nil {
		t.Fatal(err)
	}
	starts := func(day string) []time.Time {
		t.Helper()
		out, err := sched.NextStarts(t.Context(), shared.UnionCalendar(cal), []runner.Slot{slotOfJob(t, j)}, utc(day, 0, 0), 1)
		if err != nil {
			t.Fatal(err)
		}
		var ats []time.Time
		for _, s := range out {
			ats = append(ats, s.At)
		}
		return ats
	}
	// US closed, Tokyo open: the rate of the day is written 15 minutes after the Tokyo close.
	if got := starts("2026-11-26"); len(got) != 1 || !got[0].Equal(utc("2026-11-26", 6, 45)) {
		t.Errorf("starts on the US holiday %v, want one at 06:45 UTC", got)
	}
	// Both open: after the last of the two sessions, the US close.
	if got := starts("2026-11-25"); len(got) != 1 || !got[0].Equal(utc("2026-11-25", 21, 15)) {
		t.Errorf("starts on a day of both markets %v, want one at 21:15 UTC", got)
	}
	// Both closed: no start.
	if got := starts("2026-11-28"); len(got) != 0 {
		t.Errorf("starts on a day of no market %v", got)
	}
}

// covers: A4
func TestFxContractExpectsUnionDays(t *testing.T) {
	t.Parallel()
	days := func(ds ...string) completeness.Calendar {
		return completeness.FuncCalendar{
			SessionsFn: func(from, to completeness.ObservationDay) []completeness.ObservationDay {
				var out []completeness.ObservationDay
				for _, d := range ds {
					if o := completeness.ObservationDay(d); o >= from && o <= to {
						out = append(out, o)
					}
				}
				return out
			},
			ShiftFn: func(day completeness.ObservationDay, n int) completeness.ObservationDay {
				for _, d := range ds {
					if completeness.ObservationDay(d) > day {
						if n--; n == 0 {
							return completeness.ObservationDay(d)
						}
					}
				}
				return day
			},
		}
	}
	us := days("2026-11-24", "2026-11-25", "2026-11-27")
	jp := days("2026-11-24", "2026-11-26", "2026-11-27")
	c, err := Contract(us, jp)
	if err != nil {
		t.Fatal(err)
	}
	got := c.Expected.Calendar.Sessions("2026-11-24", "2026-11-30")
	want := []completeness.ObservationDay{"2026-11-24", "2026-11-25", "2026-11-26", "2026-11-27"}
	if !slices.Equal(got, want) {
		t.Errorf("expected days %v, want the union %v", got, want)
	}
	if got := c.Expected.Calendar.Shift("2026-11-25", 1); got != "2026-11-26" {
		t.Errorf("one session after 11-25 is %s, want the Tokyo-only day 2026-11-26", got)
	}
}

func newMarketIntraday(t *testing.T, cal clock.Calendar, ids []string, br *snapBroker, st *slotStore, clk *stepClock) contracts.Job {
	t.Helper()
	j := newIntraday(t, br, st, clk)
	j, err := WithCalendars(j, cal, ids)
	if err != nil {
		t.Fatal(err)
	}
	return j
}

// slotInstants are the distinct instants the keys of the day fall due at.
func slotInstants(t *testing.T, j contracts.Job, day contracts.Day) []time.Time {
	t.Helper()
	keys, _, err := j.Plan(t.Context(), day)
	if err != nil {
		t.Fatal(err)
	}
	var out []time.Time
	for _, k := range keys {
		at, ok := j.(runner.KeyDue).KeyDueAt(string(day), k.SubjectKey)
		if !ok {
			t.Fatalf("key %s has no due instant", k.SubjectKey)
		}
		if !slices.ContainsFunc(out, at.Equal) {
			out = append(out, at)
		}
	}
	slices.SortFunc(out, func(a, b time.Time) int { return a.Compare(b) })
	return out
}

// covers: A2
func TestFxIntradayCoversEveryMarketSession(t *testing.T) {
	t.Parallel()
	cal := marketCal()
	clk := &stepClock{t: utc("2026-11-25", 10, 0)}
	br := &snapBroker{bid: new(153.40), ask: new(153.44)}
	st := newSlotStore()
	j := newMarketIntraday(t, cal, marketIDs, br, st, clk)

	t.Run("slots lie in the sessions of every market", func(t *testing.T) {
		got := slotInstants(t, j, "2026-11-25")
		// Tokyo 00:00 to 06:00 and New York 14:30 to 20:30, every 30 minutes, the last 30 minutes before the close.
		if len(got) != 26 || !got[0].Equal(utc("2026-11-25", 0, 0)) || !got[12].Equal(utc("2026-11-25", 6, 0)) ||
			!got[13].Equal(utc("2026-11-25", 14, 30)) || !got[25].Equal(utc("2026-11-25", 20, 30)) {
			t.Errorf("slots %v", got)
		}
		// On the US holiday only the Tokyo session has slots.
		if got := slotInstants(t, j, "2026-11-26"); len(got) != 13 || !got[12].Equal(utc("2026-11-26", 6, 0)) {
			t.Errorf("slots on the US holiday %v", got)
		}
	})
	t.Run("both closed asks nothing", func(t *testing.T) {
		keys, _, _ := j.Plan(t.Context(), "2026-11-25")
		if res := j.Run(t.Context(), "2026-11-25", keys); res.Err != nil || len(br.asked) != 0 {
			t.Fatalf("run at 10:00 UTC, between the sessions: %+v, %d snapshots", res, len(br.asked))
		}
	})
	t.Run("in the Tokyo session of a US holiday it refreshes the day", func(t *testing.T) {
		clk.set(utc("2026-11-26", 3, 10))
		keys, _, _ := j.Plan(t.Context(), "2026-11-26")
		if res := j.Run(t.Context(), "2026-11-26", keys); res.Err != nil || res.Usable != 1 || len(br.asked) != 1 {
			t.Fatalf("run in the Tokyo session: %+v, %d snapshots", res, len(br.asked))
		}
		for k, r := range st.rows {
			if r.RateDay.Format(dayLayout) != "2026-11-26" {
				t.Errorf("row %s is of day %s, want 2026-11-26", k, r.RateDay.Format(dayLayout))
			}
		}
	})
	t.Run("overlapping sessions give one slot", func(t *testing.T) {
		twin := fakeCal{"A": cal["XTKS"], "B": cal["XTKS"]}
		jj := newMarketIntraday(t, twin, []string{"A", "B"}, br, newSlotStore(), clk)
		keys, _, _ := jj.Plan(t.Context(), "2026-11-25")
		if got := slotInstants(t, jj, "2026-11-25"); len(got) != 13 || len(keys) != 13*len(slotPairs(jj)) {
			t.Errorf("%d slots and %d keys for two identical sessions", len(got), len(keys))
		}
	})
}

func slotPairs(j contracts.Job) []string {
	var out []string
	for _, p := range j.(*intradayJob).pairs {
		out = append(out, p.Pair)
	}
	return out
}
