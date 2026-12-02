package completeness_test

import (
	"testing"

	c "github.com/andrewrong/optdesk/internal/store/completeness"
)

func oneDay() c.Contract {
	con := dgs2()
	con.Expected.Start = "2026-11-02"
	con.Expected.Subjects = []c.Subject{{ID: "DGS2", Start: "2026-11-02"}}
	return con
}

func TestSourceAbsentEvidence(t *testing.T) {
	t.Parallel()
	covering := &c.Evidence{Source: "fred", From: "2026-10-30", To: "2026-11-10"}
	notCovering := &c.Evidence{Source: "fred", From: "2026-11-03", To: "2026-11-10"}
	tests := []struct {
		name string
		asOf c.ObservationDay
		rows []c.Stored
		want c.GapState
	}{
		{"evidence past the lag abandons", "2026-11-10", []c.Stored{row("2026-11-02", c.StatusSourceAbsent, "", covering)}, c.GapAbandoned},
		{"evidence inside the lag only waits", "2026-11-05", []c.Stored{row("2026-11-02", c.StatusSourceAbsent, "", covering)}, c.GapPending},
		{"range that does not cover the day is no evidence", "2026-11-10", []c.Stored{row("2026-11-02", c.StatusSourceAbsent, "", notCovering)}, c.GapOverdue},
		{"source_absent without evidence is no evidence", "2026-11-10", []c.Stored{row("2026-11-02", c.StatusSourceAbsent, "", nil)}, c.GapOverdue},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			gs := c.Gaps(oneDay(), tc.asOf, tc.rows)
			if len(gs) == 0 || gs[0].Key.Day != "2026-11-02" || gs[0].State != tc.want {
				t.Fatalf("gaps = %+v, want first state %s", gs, tc.want)
			}
			if gs[0].Requestable() != (tc.want != c.GapAbandoned) {
				t.Fatalf("requestable = %v for %s", gs[0].Requestable(), tc.want)
			}
		})
	}
}

func TestAbandonedGapReopensOnValue(t *testing.T) {
	t.Parallel()
	ev := &c.Evidence{Source: "fred", From: "2026-10-30", To: "2026-11-10"}
	rows := []c.Stored{row("2026-11-02", c.StatusSourceAbsent, "", ev), row("2026-11-02", c.StatusOK, "3.9", nil)}
	if gs := c.Gaps(oneDay(), "2026-11-10", rows); len(gs) == 0 || gs[0].Key.Day == "2026-11-02" {
		t.Fatalf("a later value must close the key, gaps = %+v", gs)
	}
}

func TestNoPermanentGiveUpOnEmpty(t *testing.T) {
	t.Parallel()
	empties := []c.Stored{
		row("2026-11-02", c.StatusMissing, "", nil),
		row("2026-11-02", c.StatusMissing, "", nil),
		row("2026-11-02", c.StatusOK, "", nil),
	}
	gs := c.Gaps(oneDay(), "2027-03-01", empties)
	if len(gs) == 0 || gs[0].State != c.GapOverdue || !gs[0].Requestable() {
		t.Fatalf("repeated empty answers long past the lag must stay overdue and requestable, got %+v", gs)
	}
}
