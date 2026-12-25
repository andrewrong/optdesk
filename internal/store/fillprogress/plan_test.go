package fillprogress_test

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/fillprogress"
)

var at = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

// days returns the days of December 2026 with the given numbers.
func days(n ...int) []contracts.Day {
	out := []contracts.Day{}
	for _, d := range n {
		out = append(out, day(d))
	}
	return out
}

func day(n int) contracts.Day {
	return contracts.Day(time.Date(2026, 12, n, 0, 0, 0, 0, time.UTC).Format(time.DateOnly))
}

func span(from, to int) fillprogress.Range { return fillprogress.Range{From: day(from), To: day(to)} }

func wantRanges(t *testing.T, got []fillprogress.Range, want ...fillprogress.Range) {
	t.Helper()
	if len(got) == 0 && len(want) == 0 {
		return
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ranges = %v, want %v", got, want)
	}
}

// covers: A1
func TestPlanHoleIsOneRange(t *testing.T) {
	t.Parallel()
	// The 5th and 6th are not expected days (a weekend), so the hole 4, 7, 8 is one run.
	expected := days(1, 2, 3, 4, 7, 8, 9, 10)
	p, got := fillprogress.Plan(fillprogress.Progress{}, expected, days(1, 2, 3, 9, 10), at)
	wantRanges(t, got, span(4, 8))
	if p.DoneThrough != day(3) || p.GapFrom != day(4) || p.StartDay != day(1) {
		t.Fatalf("progress = %+v, want start 1, done through 3, gap from 4", p)
	}
}

// covers: A2
func TestPlanAdvancesAndLooksForwardOnly(t *testing.T) {
	t.Parallel()
	expected := days(1, 2, 3, 4, 7, 8)
	p, _ := fillprogress.Plan(fillprogress.Progress{}, expected, days(1, 2, 8), at)
	p, got := fillprogress.Plan(p, expected, days(1, 2, 3, 4, 7, 8), at)
	wantRanges(t, got)
	if p.DoneThrough != day(8) || p.GapFrom != "" {
		t.Fatalf("progress = %+v, want done through 8 and no gap", p)
	}
	// Days up to DoneThrough are not looked at again, even when their data is gone.
	p, got = fillprogress.Plan(p, days(1, 2, 3, 4, 7, 8, 9), days(9), at)
	wantRanges(t, got)
	if p.DoneThrough != day(9) || p.StartDay != day(1) {
		t.Fatalf("progress = %+v, want start 1 and done through 9", p)
	}
}

// covers: A3
func TestPlanNewSubjectFullThenRealStart(t *testing.T) {
	t.Parallel()
	expected := days(1, 2, 3, 4, 7)
	p, got := fillprogress.Plan(fillprogress.Progress{DatasetID: "d", SubjectKey: "s"}, expected, nil, at)
	wantRanges(t, got, span(1, 7))
	if p.StartDay != "" || p.DoneThrough != "" || p.DatasetID != "d" || p.SubjectKey != "s" {
		t.Fatalf("progress = %+v, want no start and nothing done", p)
	}
	p = fillprogress.Answered(p, got, days(3, 4, 7), at)
	p, got = fillprogress.Plan(p, expected, days(3, 4, 7), at)
	wantRanges(t, got)
	if p.StartDay != day(3) || p.DoneThrough != day(7) || p.GapFrom != "" {
		t.Fatalf("progress = %+v, want start 3 and done through 7", p)
	}

	// The first request fails and a day that becomes due during the backoff has a value first: the source never
	// answered for 1 to 3, so no start is written and they are requested again.
	p, got = fillprogress.Plan(fillprogress.Progress{}, days(1, 2, 3), nil, at)
	p = fillprogress.Failed(p, got, at, "source down")
	soon := at.Add(30 * time.Minute)
	p, got = fillprogress.Plan(p, days(1, 2, 3, 4), nil, soon)
	wantRanges(t, got, span(4, 4))
	p = fillprogress.Answered(p, got, days(4), soon)
	p, got = fillprogress.Plan(p, days(1, 2, 3, 4), days(4), soon)
	wantRanges(t, got)
	if p.StartDay != "" || p.DoneThrough != "" || p.GapFrom != day(1) {
		t.Fatalf("progress = %+v, want no start and gap from 1", p)
	}
	later := at.Add(time.Hour)
	p, got = fillprogress.Plan(p, days(1, 2, 3, 4), days(4), later)
	wantRanges(t, got, span(1, 3))

	// The start follows once the source answered empty for them on two days.
	p = fillprogress.Answered(p, got, days(4), later)
	p, got = fillprogress.Plan(p, days(1, 2, 3, 4), days(4), later)
	wantRanges(t, got)
	p, got = fillprogress.Plan(p, days(1, 2, 3, 4), days(4), later.AddDate(0, 0, 1))
	wantRanges(t, got, span(1, 3))
	p = fillprogress.Answered(p, got, days(4), later.AddDate(0, 0, 1))
	p, got = fillprogress.Plan(p, days(1, 2, 3, 4), days(4), later.AddDate(0, 0, 1))
	wantRanges(t, got)
	if p.StartDay != day(4) || p.DoneThrough != day(4) {
		t.Fatalf("progress = %+v, want start 4 and done through 4", p)
	}
}

// covers: A4
func TestPlanEmptyAnswerNeedsTwoDays(t *testing.T) {
	t.Parallel()
	expected := days(1, 2, 3, 4, 7, 8)
	later := days(1, 4, 8) // 2, 3 and 7 have no value
	ask := func(p fillprogress.Progress, valued []contracts.Day, when time.Time) (fillprogress.Progress, []fillprogress.Range) {
		p, r := fillprogress.Plan(p, expected, valued, when)
		return fillprogress.Plan(fillprogress.Answered(p, r, valued, when), expected, valued, when)
	}

	p, _ := ask(fillprogress.Progress{}, later, at)
	p, got := ask(p, later, at.Add(time.Hour)) // the same day does not count twice
	wantRanges(t, got)
	if p.DoneThrough != day(1) || p.EmptyTries != 1 {
		t.Fatalf("after one day: %+v, want done through 1 and 1 empty try", p)
	}
	p, got = ask(p, later, at.AddDate(0, 0, 1))
	wantRanges(t, got)
	if p.DoneThrough != day(8) || p.GapFrom != "" || p.EmptyTries != 0 ||
		!reflect.DeepEqual(p.Skipped, days(2, 3, 7)) {
		t.Fatalf("after two days: %+v, want 2, 3 and 7 skipped", p)
	}

	// A day that joins the gap later and was never answered empty is not passed with it: 2 and 3 are empty on two
	// days, the request for 2 to 4 fails, and then 5 has a value.
	third := at.AddDate(0, 0, 2)
	expected = days(1, 2, 3)
	p, _ = ask(fillprogress.Progress{}, days(1), at)
	p, got = ask(p, days(1), at.AddDate(0, 0, 1))
	wantRanges(t, got)
	p, got = fillprogress.Plan(p, days(1, 2, 3, 4), days(1), third)
	wantRanges(t, got, span(2, 4))
	p = fillprogress.Failed(p, got, third, "source down")
	p, got = fillprogress.Plan(p, days(1, 2, 3, 4, 5), days(1), third)
	wantRanges(t, got, span(5, 5))
	p = fillprogress.Answered(p, got, days(1, 5), third)
	p, got = fillprogress.Plan(p, days(1, 2, 3, 4, 5), days(1, 5), third)
	// 4 is a new gap: the failure of the old one does not hold it.
	wantRanges(t, got, span(4, 4))
	if !reflect.DeepEqual(p.Skipped, days(2, 3)) || p.DoneThrough != day(3) || p.GapFrom != day(4) {
		t.Fatalf("tail never answered: %+v, want only 2 and 3 skipped and gap from 4", p)
	}
	expected = days(1, 2, 3, 4, 7, 8)

	// Without any later value the progress stays, however often the source answers empty.
	p, _ = ask(fillprogress.Progress{}, days(1), at)
	p, _ = ask(p, days(1), at.AddDate(0, 0, 1))
	p, _ = ask(p, days(1), at.AddDate(0, 0, 2))
	p, got = fillprogress.Plan(p, expected, days(1), at.AddDate(0, 0, 2).Add(4*time.Hour))
	wantRanges(t, got, span(2, 8))
	if p.DoneThrough != day(1) || len(p.Skipped) != 0 {
		t.Fatalf("no later value: %+v, want done through 1 and nothing skipped", p)
	}
}

// covers: A5
func TestPlanBackoffKeepsNewDays(t *testing.T) {
	t.Parallel()
	expected := days(1, 2, 3)
	p, asked := fillprogress.Plan(fillprogress.Progress{}, expected, days(1), at)
	now := at
	for i, wait := range []time.Duration{time.Hour, 4 * time.Hour, 24 * time.Hour, 7 * 24 * time.Hour, 7 * 24 * time.Hour} {
		p = fillprogress.Failed(p, asked, now, "source down")
		var got []fillprogress.Range
		p, got = fillprogress.Plan(p, expected, days(1), now.Add(wait-time.Second))
		wantRanges(t, got)
		if p.FailCount != i+1 || p.LastError != "source down" || !p.NextTryAt.Equal(now.Add(wait)) {
			t.Fatalf("failure %d: %+v, want next try %v after it", i+1, p, wait)
		}
		now = now.Add(wait)
		p, got = fillprogress.Plan(p, expected, days(1), now)
		wantRanges(t, got, span(2, 3))
	}

	// A day that becomes due during the backoff is requested; its answer or failure leaves the old gap's time, and
	// the day has a backoff of its own.
	p = fillprogress.Failed(p, asked, now, "source down")
	next := p.NextTryAt
	p, got := fillprogress.Plan(p, days(1, 2, 3, 4), days(1), now.Add(time.Hour))
	wantRanges(t, got, span(4, 4))
	answered := fillprogress.Answered(p, got, days(1), now.Add(time.Hour))
	if !answered.NextTryAt.Equal(next) || answered.FailCount != p.FailCount || answered.EmptyTries != p.EmptyTries {
		t.Fatalf("answer for the new day changed the old gap: %+v", answered)
	}
	p = fillprogress.Failed(p, got, now.Add(time.Hour), "not published")
	if !p.NextTryAt.Equal(next) {
		t.Fatalf("next try = %v, want %v", p.NextTryAt, next)
	}
	newAt := now.Add(time.Hour)
	for i, wait := range []time.Duration{time.Hour, 4 * time.Hour} {
		_, got = fillprogress.Plan(p, days(1, 2, 3, 4), days(1), newAt.Add(wait-time.Second))
		wantRanges(t, got)
		newAt = newAt.Add(wait)
		p, got = fillprogress.Plan(p, days(1, 2, 3, 4), days(1), newAt)
		wantRanges(t, got, span(4, 4))
		if !p.NextTryAt.Equal(next) {
			t.Fatalf("new day failure %d: next try of the gap = %v, want %v", i+1, p.NextTryAt, next)
		}
		p = fillprogress.Failed(p, got, newAt, "not published")
	}
	p, got = fillprogress.Plan(p, days(1, 2, 3, 4, 7), days(1), newAt)
	wantRanges(t, got, span(7, 7))

	// An answer for the gap ends the backoff; so does the data arriving.
	ok := fillprogress.Answered(p, []fillprogress.Range{span(2, 7)}, days(1), next)
	if ok.FailCount != 0 || !ok.NextTryAt.IsZero() || ok.LastError != "" || ok.TriedThrough != "" {
		t.Fatalf("after an answer: %+v, want no backoff", ok)
	}
	p, got = fillprogress.Plan(p, days(1, 2, 3, 4, 7), days(1, 2, 3, 4, 7), newAt)
	wantRanges(t, got)
	if p.FailCount != 0 || !p.NextTryAt.IsZero() || p.LastError != "" {
		t.Fatalf("after the data arrived: %+v, want no backoff", p)
	}

	heldDayBreaksRanges(t)
}

// heldDayBreaksRanges: the gap 2 to 3 fails at 12:00 and day 4 on its own at 12:50. At 13:00 the gap is due again and
// day 4 is still held, so a later due day is a range of its own.
func heldDayBreaksRanges(t *testing.T) {
	t.Helper()
	p, asked := fillprogress.Plan(fillprogress.Progress{}, days(1, 2, 3), days(1), at)
	p = fillprogress.Failed(p, asked, at, "source down")
	p, asked = fillprogress.Plan(p, days(1, 2, 3, 4), days(1), at.Add(50*time.Minute))
	wantRanges(t, asked, span(4, 4))
	p = fillprogress.Failed(p, asked, at.Add(50*time.Minute), "not published")
	p, got := fillprogress.Plan(p, days(1, 2, 3, 4, 7), days(1), at.Add(time.Hour))
	wantRanges(t, got, span(2, 3), span(7, 7))

	// That request fails too: day 4 was not in it and does not take the gap's 4 hours. Day 7 waits with day 4, at
	// least 1 hour.
	p = fillprogress.Failed(p, got, at.Add(time.Hour), "source down")
	_, got = fillprogress.Plan(p, days(1, 2, 3, 4, 7), days(1), at.Add(2*time.Hour-time.Second))
	wantRanges(t, got)
	p, got = fillprogress.Plan(p, days(1, 2, 3, 4, 7), days(1), at.Add(2*time.Hour))
	wantRanges(t, got, span(4, 7))
	// When the gap is due again, the days that never failed with it stay a range of their own.
	p, got = fillprogress.Plan(p, days(1, 2, 3, 4, 7), days(1), at.Add(5*time.Hour))
	wantRanges(t, got, span(2, 3), span(4, 7))
	p = fillprogress.Failed(p, got, at.Add(5*time.Hour), "source down")
	wantBackoff(t, p, 3, at.Add(29*time.Hour))
	_, got = fillprogress.Plan(p, days(1, 2, 3, 4, 7), days(1), at.Add(9*time.Hour))
	wantRanges(t, got, span(4, 7))
}

// gapFailedFourTimes gives the progress of a subject with a value on day 1 whose request for 2 to 3 failed four
// times, and the time of the fourth failure.
func gapFailedFourTimes(t *testing.T) (fillprogress.Progress, time.Time) {
	t.Helper()
	p, now := fillprogress.Progress{}, at
	for i := range 4 {
		if i > 0 {
			now = p.NextTryAt
		}
		var got []fillprogress.Range
		p, got = fillprogress.Plan(p, days(1, 2, 3), days(1), now)
		wantRanges(t, got, span(2, 3))
		p = fillprogress.Failed(p, got, now, "source down")
	}
	return p, now
}

func wantBackoff(t *testing.T, p fillprogress.Progress, failures int, next time.Time) {
	t.Helper()
	if p.FailCount != failures || !p.NextTryAt.Equal(next) {
		t.Fatalf("fail count %d, next try %v; want %d and %v", p.FailCount, p.NextTryAt, failures, next)
	}
}

// covers: A5
func TestPlanFilledGapLeavesNoFailures(t *testing.T) {
	t.Parallel()
	p, now := gapFailedFourTimes(t)
	// 2 and 3 arrive by another path; day 4 is missing and fails for the first time.
	now = now.Add(24 * time.Hour)
	p, got := fillprogress.Plan(p, days(1, 2, 3, 4), days(1, 2, 3), now)
	wantRanges(t, got, span(4, 4))
	p = fillprogress.Failed(p, got, now, "not published")
	wantBackoff(t, p, 1, now.Add(time.Hour))
}

// covers: A5
func TestPlanNewDayKeepsItsOwnBackoffAsGap(t *testing.T) {
	t.Parallel()
	p, now := gapFailedFourTimes(t)
	// Day 4 fails on its own while the gap is held, then 2 and 3 arrive by another path.
	p, got := fillprogress.Plan(p, days(1, 2, 3, 4), days(1), now)
	wantRanges(t, got, span(4, 4))
	p = fillprogress.Failed(p, got, now, "not published")
	p, got = fillprogress.Plan(p, days(1, 2, 3, 4), days(1, 2, 3), now.Add(time.Minute))
	wantRanges(t, got)
	wantBackoff(t, p, 1, now.Add(time.Hour))
	p, got = fillprogress.Plan(p, days(1, 2, 3, 4), days(1, 2, 3), now.Add(time.Hour))
	wantRanges(t, got, span(4, 4))
	p = fillprogress.Failed(p, got, now.Add(time.Hour), "not published")
	wantBackoff(t, p, 2, now.Add(5*time.Hour))
}

// covers: A5
func TestPlanChangedGapInsideFailedDaysStartsOver(t *testing.T) {
	t.Parallel()
	p, now := gapFailedFourTimes(t)
	// Only 2 arrives by another path: the gap now starts at 3, a different gap.
	now = now.Add(time.Minute)
	p, got := fillprogress.Plan(p, days(1, 2, 3), days(1, 2), now)
	wantRanges(t, got, span(3, 3))
	wantBackoff(t, p, 0, time.Time{})
	p = fillprogress.Failed(p, got, now, "source down")
	wantBackoff(t, p, 1, now.Add(time.Hour))
}

// covers: A5
func TestPlanNewDayFailureLeavesTheDueGap(t *testing.T) {
	t.Parallel()
	// The gap is 2 and day 4 is missing too; the gap is due when day 4 is asked for alone and fails.
	expected, valued := days(1, 2, 3, 4), days(1, 3)
	later := at.Add(2 * time.Hour)
	failedOnce, asked := fillprogress.Plan(fillprogress.Progress{}, days(1, 2, 3), valued, at)
	failedOnce = fillprogress.Failed(failedOnce, asked, at, "source down")
	neverAsked, _ := fillprogress.Plan(fillprogress.Progress{}, days(1, 2, 3), valued, at)
	for name, before := range map[string]fillprogress.Progress{"failed once": failedOnce, "never failed": neverAsked} {
		p, got := fillprogress.Plan(before, expected, valued, later)
		wantRanges(t, got, span(2, 2), span(4, 4))
		p = fillprogress.Failed(p, got[1:], later, "not published")
		if p.FailCount != before.FailCount || !p.NextTryAt.Equal(before.NextTryAt) {
			t.Fatalf("%s: %+v, want the gap's count and next try unchanged", name, p)
		}
		_, got = fillprogress.Plan(p, expected, valued, later.Add(time.Hour-time.Second))
		wantRanges(t, got, span(2, 2))
	}
}

// covers: A5
func TestPlanDueGapDoesNotTakeInNewDays(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		expected []contracts.Day
		valued   []contracts.Day
		fresh    fillprogress.Range
	}{
		{"adjacent", days(1, 2, 3, 4), days(1), span(4, 4)},
		{"apart", days(1, 2, 3, 4, 7), days(1, 4), span(7, 7)},
	} {
		for _, perRange := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s per range %v", tc.name, perRange), func(t *testing.T) {
				t.Parallel()
				p, _ := gapFailedFourTimes(t)
				now := p.NextTryAt
				p, got := fillprogress.Plan(p, tc.expected, tc.valued, now)
				wantRanges(t, got, span(2, 3), tc.fresh)
				if perRange {
					for _, r := range got {
						p = fillprogress.Failed(p, []fillprogress.Range{r}, now, "source down")
					}
				} else {
					p = fillprogress.Failed(p, got, now, "source down")
				}
				wantBackoff(t, p, 5, now.Add(7*24*time.Hour))
				_, got = fillprogress.Plan(p, tc.expected, tc.valued, now.Add(time.Hour-time.Second))
				wantRanges(t, got)
				_, got = fillprogress.Plan(p, tc.expected, tc.valued, now.Add(time.Hour))
				wantRanges(t, got, tc.fresh)
			})
		}
	}
}
