package fillprogress_test

import (
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/fillprogress"
)

// noon of the n-th day of December 2026, when that day is due.
func noon(n int) time.Time { return time.Date(2026, 12, n, 12, 0, 0, 0, time.UTC) }

// through returns the days of December from the 1st to the n-th.
func through(n int) []contracts.Day {
	var out []contracts.Day
	for d := 1; d <= n; d++ {
		out = append(out, day(d))
	}
	return out
}

// askEmpty plans and gets an empty answer on each day from the 3rd to the last, for a subject with data up to the 2nd.
func askEmpty(t *testing.T, last int) fillprogress.Progress {
	t.Helper()
	var p fillprogress.Progress
	for n := 3; n <= last; n++ {
		next, ranges := fillprogress.Plan(p, through(n), days(1, 2), noon(n))
		wantRanges(t, ranges, span(3, n))
		p = fillprogress.Answered(next, ranges, days(1, 2), noon(n))
	}
	return p
}

func TestPlanLongEmptyAsksWeekly(t *testing.T) {
	t.Parallel()
	// covers: A6
	p := askEmpty(t, 7) // empty on the 3rd, 4th, 5th, 6th and 7th
	for n := 8; n < 14; n++ {
		next, ranges := fillprogress.Plan(p, through(n), days(1, 2), noon(n))
		wantRanges(t, ranges)
		if next.GapFrom != day(3) {
			t.Fatalf("progress on the %dth = %+v, want the gap kept", n, next)
		}
		p = next
	}
	p, ranges := fillprogress.Plan(p, through(14), days(1, 2), noon(14))
	wantRanges(t, ranges, span(3, 14))
	p = fillprogress.Answered(p, ranges, days(1, 2), noon(14))
	p, ranges = fillprogress.Plan(p, through(15), days(1, 2), noon(15))
	wantRanges(t, ranges)
	_, ranges = fillprogress.Plan(p, through(21), days(1, 2), noon(21))
	wantRanges(t, ranges, span(3, 21))
}

func TestPlanLongEmptyRecovers(t *testing.T) {
	t.Parallel()
	// covers: A7
	p := askEmpty(t, 7)
	p, ranges := fillprogress.Plan(p, through(8), days(1, 2), noon(8))
	wantRanges(t, ranges)
	// The 9th gets a value: trading resumed. The days answered empty on two days or more (3 to 6) are passed and the
	// rest is asked at once.
	p, ranges = fillprogress.Plan(p, through(10), days(1, 2, 9), noon(10))
	wantRanges(t, ranges, span(7, 8), span(10, 10))
	p = fillprogress.Answered(p, ranges, days(1, 2, 9), noon(10))
	// 7 has its second empty day now; 8 and 10 have one.
	_, ranges = fillprogress.Plan(p, through(11), days(1, 2, 9), noon(11))
	wantRanges(t, ranges, span(8, 8), span(10, 11))
}
