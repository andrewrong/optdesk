package reconcile

import (
	"context"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// keyDueJob is a scheduled job whose keys fall due at their own instants.
type keyDueJob struct {
	scheduledJob
	due map[string]time.Time
}

func (j keyDueJob) KeyDueAt(_, subject string) (time.Time, bool) {
	at, ok := j.due[subject]
	return at, ok
}

func TestKeyDueHoldsEachKeyUntilItsInstant(t *testing.T) {
	t.Parallel()
	tests := []struct {
		now          string
		heldA, heldC bool
	}{
		{"2026-11-04T13:44:00Z", true, true}, // before the slot of the job
		{"2026-11-04T14:00:00Z", false, true},
		{"2026-11-04T14:29:59Z", false, true},
		{"2026-11-04T14:30:00Z", false, false},
	}
	for _, tc := range tests {
		t.Run(tc.now, func(t *testing.T) {
			t.Parallel()
			l := bfSetup(bfDay, keyA, keyC)
			job := keyDueJob{scheduledJob: dueJob(keyA, keyC), due: map[string]time.Time{
				keyA.SubjectKey: utc("2026-11-04T14:00:00Z"),
				keyC.SubjectKey: utc("2026-11-04T14:30:00Z"),
			}}
			rec := forceRec(l, clockwork.NewFakeClockAt(utc(tc.now)), job)
			sess, err := rec.sessionsOf(context.Background(), bfDay)
			if err != nil {
				t.Fatal(err)
			}
			p, err := rec.plan(context.Background(), bfDay, sess)
			if err != nil {
				t.Fatal(err)
			}
			if p.held[keyA] != tc.heldA || p.held[keyC] != tc.heldC {
				t.Fatalf("held a=%v c=%v, want %v %v", p.held[keyA], p.held[keyC], tc.heldA, tc.heldC)
			}
			due, complete := dueJobsOf(p, nil)
			if wantComplete := !tc.heldA && !tc.heldC; complete != wantComplete {
				t.Fatalf("complete %v, want %v: a day with a held key keeps the cursor", complete, wantComplete)
			}
			var ran []contracts.ExpectedKey
			for _, ks := range due.keys {
				ran = append(ran, ks...)
			}
			want := 0
			for _, h := range []bool{tc.heldA, tc.heldC} {
				if !h {
					want++
				}
			}
			if len(ran) != want {
				t.Fatalf("due keys %v, want %d", ran, want)
			}
		})
	}
}
