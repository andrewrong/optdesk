package main

import (
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// covers: A1
func TestOptionItemDoneAt95PercentAnswered(t *testing.T) {
	t.Parallel()
	w := newOP(opStock{"AAA", 20}, opStock{"BBB", 20})
	w.broker.set(opSilent, w.ids["AAA"][0])

	w.boot(t)

	for _, s := range []string{"AAA", "BBB"} {
		if got := w.stock(s).State; got != workitem.StateDone {
			t.Errorf("%s is %q, want done", s, got)
		}
	}
}

// covers: A1
func TestOptionItemDoneAt95PercentAnsweredSample(t *testing.T) {
	t.Parallel()
	stocks := opSample(t)
	w := newOP(stocks...)

	w.boot(t)

	for _, s := range stocks {
		want := workitem.StateDone
		if s.n == 0 {
			want = "" // VGT: no contract to pull, no item
		}
		if got := w.stock(s.name).State; got != want {
			t.Errorf("%s of %d contracts is %q, want %q", s.name, s.n, got, want)
		}
	}
}

// covers: A2
func TestNoQuoteCountsAsAnswered(t *testing.T) {
	t.Parallel()
	w := newOP(opStock{"AAA", 10})
	w.broker.set(opNobody, w.ids["AAA"]...)

	w.boot(t)
	w.minutes(t, 60)

	if got := w.stock("AAA").State; got != workitem.StateDone {
		t.Errorf("AAA, nobody quoting, is %q, want done", got)
	}
}

// covers: A3
func TestOptionTopUpAsksOnlyUnansweredOnce(t *testing.T) {
	t.Parallel()
	w := newOP(opStock{"AAA", 10})
	silent := w.ids["AAA"][:2]
	w.broker.set(opSilent, silent...)

	w.boot(t)
	w.minutes(t, 60)
	w.boot(t) // a restart asks no more

	for i, id := range w.ids["AAA"] {
		want := 1
		if i < 2 {
			want = 2
		}
		if got := w.broker.times(id); got != want {
			t.Errorf("contract %d was asked %d times, want %d", id, got, want)
		}
	}
	it := w.stock("AAA")
	if it.State != workitem.StateGivenUp || !strings.Contains(it.SourceReply, "缺 2 张") {
		t.Errorf("AAA is %q with reply %q, want given up saying 2 are missing", it.State, it.SourceReply)
	}
}

// covers: A4
func TestOptionItemSettlesAfterWindow(t *testing.T) {
	t.Parallel()
	w := newOP(opStock{"AAA", 10})
	w.broker.set(opBroken, w.ids["AAA"]...)

	w.boot(t)
	w.minutes(t, 30)
	early := w.broker.calls()
	if early <= len(w.ids["AAA"]) {
		t.Errorf("asked %d contracts inside the window, want the failed ones asked again", early)
	}
	w.minutes(t, 90) // past 15:30
	it := w.stock("AAA")
	if it.State != workitem.StateGivenUp || !strings.Contains(it.SourceReply, "缺 10 张") {
		t.Errorf("AAA is %q with reply %q, want given up saying 10 are missing", it.State, it.SourceReply)
	}
	closed := w.broker.calls()
	w.hours(t, 30)
	if got := w.broker.calls(); got != closed {
		t.Errorf("asked %d contracts after the window", got-closed)
	}
}

// covers: A7
func TestRestartInsideWindowPullsOnlyOpenStocks(t *testing.T) {
	t.Parallel()
	w := newOP(opStock{"AAA", 60}, opStock{"BBB", 60}) // one call of the broker for each
	w.broker.set(opBroken, w.ids["BBB"]...)
	w.boot(t)
	before := w.broker.times(w.ids["AAA"][0])
	w.broker.set(opQuoted, w.ids["BBB"]...)
	// The process stopped inside the run of BBB: its item is left running.
	it := w.stock("BBB")
	it.State, it.Deadline = workitem.StateRunning, opOpen.Add(25*time.Minute)
	w.items.items[it.Key] = it

	w.clk.Advance(10 * time.Minute)
	w.boot(t)

	if got := w.broker.times(w.ids["AAA"][0]); got != before {
		t.Errorf("AAA was asked %d times after the restart", got-before)
	}
	for _, s := range []string{"AAA", "BBB"} {
		if got := w.stock(s).State; got != workitem.StateDone {
			t.Errorf("%s is %q, want done", s, got)
		}
	}
}

// covers: A8
func TestOptionJobsNeverReachOldJudgement(t *testing.T) {
	t.Parallel()
	w := newOP(opStock{"AAA", 10}, opStock{"BBB", 10})
	w.broker.set(opSilent, w.ids["AAA"]...)
	w.broker.set(opBroken, w.ids["BBB"]...)
	w.old = &oldJudge{}

	w.boot(t)
	w.minutes(t, 120)
	w.boot(t)

	if w.old.marks != 0 || w.old.gaps != 0 {
		t.Fatalf("the old judgement was read: marks %d times, gaps %d times", w.old.marks, w.old.gaps)
	}
	if w.stock("AAA").State == "" {
		t.Fatal("no item of the run: the ledger judged nothing")
	}
}
