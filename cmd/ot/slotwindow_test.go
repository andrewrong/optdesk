package main

import (
	"strings"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/positionmarks"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store"
)

// lateMarks is a restart-sensitive job whose slot is 40m after the close and which declares no Window(), so the
// window of the scheduler ends at the close: the shape position_marks had before it got a Window().
type lateMarks struct {
	marksJob
	id string
}

func (j lateMarks) ID() string { return j.id }
func (lateMarks) Schedule() (string, string, string, time.Duration) {
	return "XNYS", "session_close", "", 40 * time.Minute
}
func (lateMarks) RestartSensitive() bool { return true }

// covers: A1
func TestAssemblyRejectsSlotAtOrAfterWindowEnd(t *testing.T) {
	t.Parallel()
	r := newMarkRig(t, true)
	r.a.deps.newCalendar = func(clock.SessionSource) clock.Calendar { return sessionCal{} }
	r.a.deps.withMarksMarket = func(_ contracts.Job, m shared.Market) (contracts.Job, error) { return lateMarks{id: m.ID}, nil }
	err := runWired(r.a, []string{"--day", "2026-11-06"})
	if err == nil {
		t.Fatal("the assembly accepted a slot after the end of its window")
	}
	if !strings.Contains(err.Error(), "position_marks") {
		t.Errorf("the error does not name the job: %v", err)
	}
}

// The jobs the production constructors build start before their windows end: the assembly accepts them.
func TestAssembledJobsSlotBeforeWindowEnd(t *testing.T) {
	t.Parallel()
	r := newMarkRig(t, true)
	r.a.deps.newCalendar = func(clock.SessionSource) clock.Calendar { return sessionCal{} }
	r.a.deps.newPositionMarks = positionmarks.New
	var ids []string
	rec := r.a.deps.newReconciler
	r.a.deps.newReconciler = func(
		o store.OpsLedger, s store.SchedulerLedger, c clock.Calendar, k clockwork.Clock, js []contracts.Job, w runner.WindowRule, kr runner.KeyRunner,
	) (runner.Reconciler, runner.Backfiller) {
		for _, j := range js {
			ids = append(ids, j.ID())
		}
		return rec(o, s, c, k, js, w, kr)
	}
	if err := runWired(r.a, []string{"--day", "2026-11-06"}); err != nil {
		t.Fatal(err)
	}
	if len(ids) == 0 {
		t.Fatal("no jobs assembled")
	}
}
