package fillprogress_test

import (
	"reflect"
	"testing"

	"github.com/andrewrong/optdesk/internal/store/fillprogress"
)

// covers: A6
func TestAuditStepsBackToFirstHole(t *testing.T) {
	t.Parallel()
	expected := days(1, 2, 3, 4, 7, 8, 9)
	done := fillprogress.Progress{StartDay: day(2), DoneThrough: day(8), Skipped: days(3)}

	// Day 1 is before the start, 3 is confirmed absent and 9 is after DoneThrough: none is a hole.
	if got := fillprogress.Audit(done, expected, days(2, 4, 7, 8), at); !reflect.DeepEqual(got, done) {
		t.Fatalf("no hole: %+v, want unchanged", got)
	}

	p := fillprogress.Audit(done, expected, days(2, 8), at)
	if p.DoneThrough != day(3) || p.GapFrom != day(4) || p.StartDay != day(2) {
		t.Fatalf("holes at 4 and 7: %+v, want done through 3 and gap from 4", p)
	}
	_, got := fillprogress.Plan(p, expected, days(2, 8), at)
	wantRanges(t, got, span(4, 7), span(9, 9))

	// A hole at the start day leaves nothing done, and the start stays.
	p = fillprogress.Audit(done, expected, days(4, 7, 8), at)
	if p.DoneThrough != "" || p.GapFrom != day(2) || p.StartDay != day(2) {
		t.Fatalf("hole at the start: %+v, want nothing done and gap from 2", p)
	}
}
