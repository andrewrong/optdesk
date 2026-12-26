package main

import (
	"context"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/quotesnapshot"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// The first slot of quote_snapshot of 12-24 is 09:45 in New York, with 10 minutes of grace.
var quoteSlot = time.Date(2026, 12, 24, 14, 45, 0, 0, time.UTC)

// quoteWorld is a world at now with quote_snapshot over a gateway that fails every snapshot.
func quoteWorld(now time.Time) (*adWorld, *awayBroker) {
	w, gateway := newAD(now), &awayBroker{}
	w.old = &oldJudge{}
	w.make = func(t *testing.T) []contracts.Job {
		t.Helper()
		j, err := quotesnapshot.New(gateway, storedInst{}, &qsWriter{}, w.clk)
		if err != nil {
			t.Fatal(err)
		}
		return []contracts.Job{j}
	}
	return w, gateway
}

// minute advances the clock minute by minute, with the console turns after each.
func (w *adWorld) minute(t *testing.T, n int) {
	t.Helper()
	for range n {
		w.clk.Advance(time.Minute)
		w.turn(t)
	}
}

// covers: A4
func TestOptionItemSettlesAfterWindowQuoteSnapshot(t *testing.T) {
	t.Parallel()
	t.Run("three tries inside the window", func(t *testing.T) {
		t.Parallel()
		w, gateway := quoteWorld(quoteSlot)

		w.boot(t)
		w.minute(t, 20)

		if gateway.asked != 3 {
			t.Errorf("the gateway was asked %d times, want 3", gateway.asked)
		}
		if got := w.item("obs.quote_snapshot", "0945", opDay).State; got != workitem.StateGivenUp {
			t.Errorf("slot 0945 is %q, want given up", got)
		}
		if marks, gaps := w.old.reads(); marks != 0 || gaps != 0 {
			t.Errorf("the old judgement was read: marks %d times, gaps %d times", marks, gaps)
		}
	})
	t.Run("a start after the window asks nothing", func(t *testing.T) {
		t.Parallel()
		w, gateway := quoteWorld(quoteSlot.Add(-15 * time.Minute))
		w.boot(t)
		w.clk.Advance(26 * time.Minute) // the process is away over the whole window

		w.boot(t)
		w.minute(t, 20)

		if gateway.asked != 0 {
			t.Errorf("the gateway was asked %d times after the window", gateway.asked)
		}
		if got := w.item("obs.quote_snapshot", "0945", opDay).State; got != workitem.StateGivenUp {
			t.Errorf("slot 0945 is %q, want given up", got)
		}
	})
}

// listStandIn is a list job of the option pull, with one key, whose runs all answer err.
type listStandIn struct {
	err  contracts.TypedError
	runs int
}

func (*listStandIn) ID() string { return "option_list_preopen" }

func (*listStandIn) Rules() runner.JobRules {
	return runner.JobRules{Scheduled: true, Calendar: "XNYS", Anchor: "session_open", RunBound: 10 * time.Minute}
}

func (*listStandIn) Plan(context.Context, contracts.Day) ([]contracts.ExpectedKey, string, error) {
	return []contracts.ExpectedKey{{DatasetID: "master.option_list", SubjectKey: "all"}}, "", nil
}

func (j *listStandIn) Run(context.Context, contracts.Day, []contracts.ExpectedKey) contracts.JobResult {
	j.runs++
	return contracts.JobResult{Err: j.err}
}

// covers: A8
func TestOptionJobsNeverReachOldJudgementListJob(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		err   contracts.TypedError
		runs  int
		state workitem.State
	}{
		"a failing run has three tries an hour apart": {pubDown{}, 3, workitem.StateGivenUp},
		"nothing to ask ends the item": {ledgerError{kind: contracts.NoValue, text: "no names"}, 1,
			workitem.StateDone},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			job := &listStandIn{err: c.err}
			w := newAD(opOpen)
			w.old = &oldJudge{}
			w.make = func(*testing.T) []contracts.Job { return []contracts.Job{job} }

			w.boot(t)
			w.hours(t, 5)

			if got := w.item("master.option_list", "all", opDay).State; got != c.state || job.runs != c.runs {
				t.Errorf("item %q after %d runs, want %q after %d", got, job.runs, c.state, c.runs)
			}
			if marks, gaps := w.old.reads(); marks != 0 || gaps != 0 {
				t.Errorf("the old judgement was read: marks %d times, gaps %d times", marks, gaps)
			}
		})
	}
}
