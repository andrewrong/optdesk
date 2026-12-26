package workitem_test

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

var now = time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)

func item(state workitem.State) workitem.Item {
	return workitem.Item{
		DatasetID: "obs.price_bar", SubjectKey: "index:SKEW", Day: contracts.Day("2026-12-24"),
		State: state, NextTryAt: now.Add(-time.Minute),
	}
}

// ibkrNoData returns the words of the captured IBKR answer "no data" for a symbol.
func ibkrNoData(t *testing.T, symbol string) string {
	t.Helper()
	raw, err := os.ReadFile("testdata/ibkr_no_data.txt")
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.SplitSeq(string(raw), "\n") {
		if strings.HasPrefix(line, "error "+symbol+" ") {
			return line
		}
	}
	t.Fatalf("no answer of %s in the sample", symbol)
	return ""
}

func TestDecideDoneItemsNeverRun(t *testing.T) {
	t.Parallel()
	// covers: A1
	cases := []struct {
		name  string
		state workitem.State
		value bool
		want  workitem.State
	}{
		{"pending with a value", workitem.StatePending, true, workitem.StateDone},
		{"retry with a value", workitem.StateRetry, true, workitem.StateDone},
		{"given up with a value", workitem.StateGivenUp, true, workitem.StateDone},
		{"confirmed none with a value", workitem.StateConfirmedNone, true, workitem.StateDone},
		{"done", workitem.StateDone, false, workitem.StateDone},
		{"confirmed none", workitem.StateConfirmedNone, false, workitem.StateConfirmedNone},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := workitem.Decide(item(c.state), workitem.Facts{Now: now, HasValue: c.value})
			if !got.Done || got.Run || got.Item.State != c.want {
				t.Fatalf("Done %v, Run %v, state %q; want done, not run, %q", got.Done, got.Run, got.Item.State, c.want)
			}
		})
	}
}

// A pending or retried item runs once its time has come, and a given up one never.
func TestDecideOpenItemsRunWhenDue(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		state workitem.State
		next  time.Time
		run   bool
	}{
		{"pending due", workitem.StatePending, now, true},
		{"retry due", workitem.StateRetry, now.Add(-time.Hour), true},
		{"retry not due", workitem.StateRetry, now.Add(time.Second), false},
		{"given up", workitem.StateGivenUp, time.Time{}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			it := item(c.state)
			it.NextTryAt = c.next
			got := workitem.Decide(it, workitem.Facts{Now: now})
			if got.Done || got.Run != c.run || got.Item.State != c.state {
				t.Fatalf("Done %v, Run %v, state %q; want open, run %v", got.Done, got.Run, got.Item.State, c.run)
			}
		})
	}
}

func TestDecideBackoffThenGivesUp(t *testing.T) {
	t.Parallel()
	// covers: A2
	it, at := item(workitem.StateRunning), now
	for i, wait := range []time.Duration{time.Hour, 4 * time.Hour, 24 * time.Hour} {
		it.State, it.Deadline = workitem.StateRunning, at.Add(time.Hour)
		got := workitem.Decide(it, workitem.Facts{Now: at, Outcome: workitem.OutcomeFailed, Reply: "timeout"})
		it = got.Item
		if got.Done || got.Run || it.State != workitem.StateRetry || it.Attempts != i+1 ||
			!it.NextTryAt.Equal(at.Add(wait)) || !it.LastTryAt.Equal(at) || !it.Deadline.IsZero() || it.SourceReply != "timeout" {
			t.Fatalf("failure %d: %+v; want retry after %v", i+1, got, wait)
		}
		at = it.NextTryAt
		if !workitem.Decide(it, workitem.Facts{Now: at}).Run {
			t.Fatalf("failure %d: not runnable after %v", i+1, wait)
		}
	}
	got := workitem.Decide(it, workitem.Facts{Now: at, Outcome: workitem.OutcomeFailed})
	if got.Done || got.Run || got.Item.State != workitem.StateGivenUp || got.Item.Attempts != 4 || !got.Item.NextTryAt.IsZero() {
		t.Fatalf("fourth failure: %+v; want given up", got)
	}
	if workitem.Decide(got.Item, workitem.Facts{Now: at.Add(365 * 24 * time.Hour)}).Run {
		t.Fatal("a given up item ran")
	}
}

func TestDecideConfirmedNoneNeedsTwoAnswersADayApart(t *testing.T) {
	t.Parallel()
	// covers: A3
	reply := ibkrNoData(t, "6981")
	answer := workitem.Facts{Now: now, HasLaterValue: true, Outcome: workitem.OutcomeNoData, Reply: reply}
	first := workitem.Decide(item(workitem.StateRunning), answer)
	it := first.Item
	if first.Done || first.Run || it.State != workitem.StateRetry || it.Attempts != 0 || it.SourceReply != reply ||
		!it.FirstNoneAt.Equal(now) || !it.NextTryAt.Equal(now.Add(24*time.Hour)) {
		t.Fatalf("first answer: %+v; want retry a day later", first)
	}

	answer.Now = now.Add(23 * time.Hour)
	early := workitem.Decide(it, answer)
	if early.Done || early.Item.State != workitem.StateRetry || !early.Item.FirstNoneAt.Equal(now) ||
		!early.Item.NextTryAt.Equal(now.Add(24*time.Hour)) {
		t.Fatalf("answer within a day: %+v; want retry at the same time", early)
	}

	answer.Now = now.Add(24 * time.Hour)
	got := workitem.Decide(early.Item, answer)
	if !got.Done || got.Run || got.Item.State != workitem.StateConfirmedNone || !got.Item.NextTryAt.IsZero() ||
		got.Item.SourceReply != reply {
		t.Fatalf("answer a day later: %+v; want confirmed none", got)
	}
}

// The two answers came while no later day had a value: the value that appears afterwards confirms there is none,
// without asking again.
func TestDecideConfirmedNoneNeedsTwoAnswersADayApartAtTheTail(t *testing.T) {
	t.Parallel()
	// covers: A3
	const day = 24 * time.Hour
	answered := func(after ...time.Duration) workitem.Item {
		it := item(workitem.StateRunning)
		for _, d := range after {
			it = workitem.Decide(it, workitem.Facts{Now: now.Add(d), Outcome: workitem.OutcomeNoData,
				Reply: ibkrNoData(t, "9501")}).Item
		}
		return it
	}
	at := now.Add(6 * day)
	for _, c := range []struct {
		name  string
		after []time.Duration
		then  workitem.Outcome
		want  workitem.State
	}{
		{"a day apart", []time.Duration{0, day}, workitem.OutcomeNone, workitem.StateConfirmedNone},
		{"five days apart", []time.Duration{0, 4 * time.Hour, 5 * day}, workitem.OutcomeNone, workitem.StateConfirmedNone},
		{"then a failure", []time.Duration{0, day}, workitem.OutcomeFailed, workitem.StateConfirmedNone},
		{"then an outage", []time.Duration{0, day}, workitem.OutcomeSourceDown, workitem.StateConfirmedNone},
		{"closer than a day", []time.Duration{0, day - time.Second}, workitem.OutcomeNone, workitem.StateRetry},
		{"one answer", []time.Duration{0}, workitem.OutcomeNone, workitem.StateRetry},
		{"closer, then a failure", []time.Duration{0, 4 * time.Hour}, workitem.OutcomeFailed, workitem.StateRetry},
		{"closer, then an outage", []time.Duration{0, 4 * time.Hour}, workitem.OutcomeSourceDown, workitem.StateRetry},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			it := answered(c.after...)
			// A failure or an outage before the later value appears does not count as an answer.
			if c.then != workitem.OutcomeNone {
				it = workitem.Decide(it, workitem.Facts{Now: at.Add(-time.Hour), Outcome: c.then}).Item
			}
			got := workitem.Decide(it, workitem.Facts{Now: at, HasLaterValue: true})
			done := c.want == workitem.StateConfirmedNone
			if got.Item.State != c.want || got.Done != done || (done && (got.Run || !got.Item.NextTryAt.IsZero())) {
				t.Fatalf("%+v; want %q", got, c.want)
			}
		})
	}
}

// An answer "no data" ends a run of failures.
func TestDecideNoDataEndsTheRunOfFailures(t *testing.T) {
	t.Parallel()
	it := item(workitem.StateRunning)
	it.Attempts = 3
	got := workitem.Decide(it, workitem.Facts{Now: now, HasLaterValue: true, Outcome: workitem.OutcomeNoData})
	if got.Item.State != workitem.StateRetry || got.Item.Attempts != 0 {
		t.Fatalf("%+v; want retry with no attempts", got)
	}
}

func TestDecideTailGapPace(t *testing.T) {
	t.Parallel()
	// covers: A4
	const day = 24 * time.Hour
	answer := workitem.Facts{Outcome: workitem.OutcomeNoData, Reply: ibkrNoData(t, "9501")}
	it := item(workitem.StateRunning)
	for _, c := range []struct{ after, wait time.Duration }{
		{0, 4 * time.Hour},
		{4 * time.Hour, 4 * time.Hour},
		{2 * day, 4 * time.Hour},
		{5*day - time.Second, 4 * time.Hour},
		{5 * day, 7 * day},
		{12 * day, 7 * day},
	} {
		answer.Now = now.Add(c.after)
		got := workitem.Decide(it, answer)
		it = got.Item
		if got.Done || got.Run || it.State != workitem.StateRetry || it.Attempts != 0 ||
			!it.NextTryAt.Equal(answer.Now.Add(c.wait)) {
			t.Fatalf("answer after %v: %+v; want the next ask %v later", c.after, got, c.wait)
		}
	}
}

func TestDecideOutageCostsNoAttempt(t *testing.T) {
	t.Parallel()
	// covers: A5
	for _, c := range []struct {
		attempts int
		want     workitem.State
	}{{0, workitem.StatePending}, {3, workitem.StateRetry}} {
		it := item(workitem.StateRunning)
		it.Attempts, it.Deadline = c.attempts, now.Add(time.Hour)
		next := it.NextTryAt
		got := workitem.Decide(it, workitem.Facts{Now: now, Outcome: workitem.OutcomeSourceDown, Reply: "not connected"})
		if got.Done || got.Run || got.Item.State != c.want || got.Item.Attempts != c.attempts ||
			!got.Item.NextTryAt.Equal(next) || !got.Item.Deadline.IsZero() || got.Item.SourceReply != "not connected" {
			t.Fatalf("%d attempts: %+v; want %q with the same next time", c.attempts, got, c.want)
		}
	}
}

func TestDecideStaleRunningIsOpen(t *testing.T) {
	t.Parallel()
	// covers: A6
	it := item(workitem.StateRunning)
	it.Deadline = now
	got := workitem.Decide(it, workitem.Facts{Now: now})
	if got.Done || got.Run || got.Item.State != workitem.StateRunning {
		t.Fatalf("at the deadline: %+v; want still running", got)
	}
	got = workitem.Decide(it, workitem.Facts{Now: now.Add(time.Second)})
	if got.Done || !got.Run || got.Item.State != workitem.StatePending || got.Item.Attempts != 0 || !got.Item.Deadline.IsZero() {
		t.Fatalf("past the deadline: %+v; want pending and runnable", got)
	}
}

// The owner asks a finished item without a value once more.
func TestReaskReopens(t *testing.T) {
	t.Parallel()
	for _, state := range []workitem.State{workitem.StateConfirmedNone, workitem.StateGivenUp} {
		it := item(state)
		it.Attempts, it.FirstNoneAt, it.NextTryAt = 4, now.Add(-48*time.Hour), time.Time{}
		got := workitem.Reask(it, now)
		if got.State != workitem.StatePending || got.Attempts != 0 || !got.NextTryAt.Equal(now) || !got.FirstNoneAt.IsZero() {
			t.Errorf("%s: %+v; want pending, due now, counted from zero", state, got)
		}
	}
	for _, state := range []workitem.State{workitem.StateDone, workitem.StateRetry, workitem.StateRunning} {
		if got := workitem.Reask(item(state), now); got != item(state) {
			t.Errorf("%s: %+v; want it unchanged", state, got)
		}
	}
}

func TestItemPastDeadlineIsSettled(t *testing.T) {
	t.Parallel()
	// covers: A6
	cutoff := now.Add(2 * time.Hour)
	hourly := []time.Duration{time.Hour, time.Hour}
	after := cutoff.Add(time.Minute)

	t.Run("an open item past its cutoff is given up with the reason", func(t *testing.T) {
		t.Parallel()
		for _, state := range []workitem.State{workitem.StatePending, workitem.StateRetry, workitem.StateRunning} {
			it := item(state)
			it.SourceReply = "gateway down"
			got := workitem.Decide(it, workitem.Facts{Now: after, Cutoff: cutoff})
			if got.Item.State != workitem.StateGivenUp || got.Run || got.Done || !got.Item.NextTryAt.IsZero() {
				t.Fatalf("%s: got %+v, want given up", state, got)
			}
			if reply := got.Item.SourceReply; !strings.Contains(reply, "deadline") || !strings.Contains(reply, "gateway down") {
				t.Fatalf("%s: reason %q; want the deadline and the last answer", state, reply)
			}
		}
	})
	t.Run("a value counts after the cutoff too", func(t *testing.T) {
		t.Parallel()
		got := workitem.Decide(item(workitem.StateGivenUp), workitem.Facts{Now: after, Cutoff: cutoff, HasValue: true})
		if got.Item.State != workitem.StateDone {
			t.Fatalf("state %q, want done", got.Item.State)
		}
	})
	t.Run("its own waits, never beyond the cutoff", func(t *testing.T) {
		t.Parallel()
		f := workitem.Facts{Now: now, Cutoff: cutoff, Waits: hourly, Outcome: workitem.OutcomeFailed, Reply: "x"}
		it := item(workitem.StateRunning)
		for _, want := range []time.Time{now.Add(time.Hour), now.Add(time.Hour)} {
			got := workitem.Decide(it, f)
			if got.Item.State != workitem.StateRetry || !got.Item.NextTryAt.Equal(want) {
				t.Fatalf("got %+v, want retry at %v", got.Item, want)
			}
			it = got.Item
		}
		if got := workitem.Decide(it, f); got.Item.State != workitem.StateGivenUp {
			t.Fatalf("state %q after the third failure, want given up", got.Item.State)
		}
		f.Now = cutoff.Add(-10 * time.Minute)
		if got := workitem.Decide(item(workitem.StateRunning), f); !got.Item.NextTryAt.Equal(cutoff) {
			t.Fatalf("next try %v, want the cutoff %v", got.Item.NextTryAt, cutoff)
		}
	})
}
