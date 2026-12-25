package fillprogress_test

import (
	"slices"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/fillprogress"
)

// answerEmpty plans and records an answer that brought nothing new for the ranges Plan asked.
func answerEmpty(p fillprogress.Progress, expected, valued []contracts.Day, when time.Time) fillprogress.Progress {
	p, asked := fillprogress.Plan(p, expected, valued, when)
	return fillprogress.Answered(p, asked, valued, when)
}

// covers: A1
func TestPlanEmptyAnswerWaitsForNextDay(t *testing.T) {
	t.Parallel()
	expected, valued := days(1, 2, 3, 4), days(1, 4)
	p := answerEmpty(fillprogress.Progress{}, expected, valued, at)
	for _, when := range []time.Time{at, at.Add(5 * time.Hour), time.Date(2026, 12, 10, 23, 59, 59, 0, time.UTC)} {
		var got []fillprogress.Range
		p, got = fillprogress.Plan(p, expected, valued, when)
		wantRanges(t, got)
	}
	_, got := fillprogress.Plan(p, expected, valued, time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC))
	wantRanges(t, got, span(2, 3))
}

// covers: A2
func TestAnsweredCountsEveryGap(t *testing.T) {
	t.Parallel()
	expected := days(1, 2, 3, 4, 7)
	// One answer covers the gaps 2 and 4.
	p := answerEmpty(fillprogress.Progress{}, expected, days(1, 3, 7), at)
	// 2 arrives: 4 is the first gap now, and it already has one empty answer, so the next day's one is its second.
	next := at.AddDate(0, 0, 1)
	p = answerEmpty(p, expected, days(1, 2, 3, 7), next)
	p, got := fillprogress.Plan(p, expected, days(1, 2, 3, 7), next)
	wantRanges(t, got)
	if !slices.Equal(p.Skipped, days(4)) || p.DoneThrough != day(7) {
		t.Fatalf("progress = %+v, want 4 skipped and done through 7", p)
	}
}

// covers: A3
func TestPlanSkipsAllConfirmedGapsTogether(t *testing.T) {
	t.Parallel()
	expected, valued := days(1, 2, 3, 4, 7, 8, 9), days(1, 3, 7, 9) // the gaps are 2, 4 and 8
	p := answerEmpty(fillprogress.Progress{}, expected, valued, at)
	p = answerEmpty(p, expected, valued, at.AddDate(0, 0, 1))
	p, got := fillprogress.Plan(p, expected, valued, at.AddDate(0, 0, 1))
	wantRanges(t, got)
	if !slices.Equal(p.Skipped, days(2, 4, 8)) || p.DoneThrough != day(9) || p.GapFrom != "" {
		t.Fatalf("progress = %+v, want 2, 4 and 8 skipped and done through 9", p)
	}
}

// covers: A4
func TestPlanNewDayNotBlockedByEmptyWait(t *testing.T) {
	t.Parallel()
	p := answerEmpty(fillprogress.Progress{}, days(1, 2, 3, 4), days(1, 3), at)
	// 7 becomes due an hour later: 2 waits for the next day and 4, with no value after it, for four hours.
	_, got := fillprogress.Plan(p, days(1, 2, 3, 4, 7), days(1, 3), at.Add(time.Hour))
	wantRanges(t, got, span(7, 7))
}

// covers: A4
func TestPlanTailGapWaitsFourHours(t *testing.T) {
	t.Parallel()
	expected, valued := days(1, 2, 3), days(1)
	// The wait is measured from the answer, also over midnight.
	late := time.Date(2026, 12, 10, 23, 0, 0, 0, time.UTC)
	p := answerEmpty(fillprogress.Progress{}, expected, valued, late)
	p, got := fillprogress.Plan(p, expected, valued, late.Add(4*time.Hour-time.Second))
	wantRanges(t, got)
	_, got = fillprogress.Plan(p, expected, valued, late.Add(4*time.Hour))
	wantRanges(t, got, span(2, 3))
}

func TestPlanFailureBackoffUnchangedByEmptyWait(t *testing.T) {
	t.Parallel()
	expected, valued := days(1, 2, 3, 4), days(1, 4)
	p := answerEmpty(fillprogress.Progress{}, expected, valued, at)
	next := at.AddDate(0, 0, 1)
	p, asked := fillprogress.Plan(p, expected, valued, next)
	p = fillprogress.Failed(p, asked, next, "retryable")
	p, got := fillprogress.Plan(p, expected, valued, next.Add(time.Hour-time.Second))
	wantRanges(t, got)
	_, got = fillprogress.Plan(p, expected, valued, next.Add(time.Hour))
	wantRanges(t, got, span(2, 3))
}
