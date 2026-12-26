package main

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// covers: A1
func TestNothingPublishedCountsAsDone(t *testing.T) {
	t.Parallel()
	w := newPub(adEvening, "fundamentals", "master_filings", "macro_events")

	w.boot(t) // the sources publish nothing on 12-24

	for dataset, subjects := range map[string][]string{
		pubFacts + pullItems: pubIssuers, pubFilings: {"cik:0000000001"}, pubMacro: {"cpi", "fomc"},
	} {
		for _, s := range subjects {
			if got := w.state(dataset, s, pubDay); got != workitem.StateDone {
				t.Errorf("%s %s is %q, want done", dataset, s, got)
			}
		}
	}
}

// covers: A1
func TestNothingPublishedCountsAsDoneBesideAFailingIssuer(t *testing.T) {
	t.Parallel()
	w := newPub(adEvening, "fundamentals")
	w.facts.bad = map[string]error{pubIssuers[0]: errors.New("sec: status 404")}
	w.facts.has = map[string]bool{pubIssuers[1]: true}

	w.boot(t)

	if got := w.state(pubFacts+pullItems, pubIssuers[0], pubDay); got != workitem.StateRetry {
		t.Errorf("the failing issuer is %q, want retry", got)
	}
	if got := w.state(pubFacts+pullItems, pubIssuers[1], pubDay); got != workitem.StateDone {
		t.Errorf("the other issuer is %q, want done", got)
	}
	if !slices.Contains(w.stored, pubIssuers[1]) {
		t.Errorf("stored facts of %v, want those of %s", w.stored, pubIssuers[1])
	}
}

// covers: A2
func TestSourceSaysNoneTwiceSettlesOneIssuerAlone(t *testing.T) {
	t.Parallel()
	w := newPub(adEvening, "fundamentals")
	w.facts.bad = map[string]error{pubIssuers[0]: cwNoFacts{}}
	w.facts.has = map[string]bool{pubIssuers[1]: true}

	w.boot(t)
	w.hours(t, 25)

	if got := w.state(pubFacts+pullItems, pubIssuers[0], pubDay); got != workitem.StateConfirmedNone {
		t.Errorf("the issuer without facts is %q, want confirmed_none", got)
	}
	if got := w.state(pubFacts+pullItems, pubIssuers[1], pubDay); got != workitem.StateDone {
		t.Errorf("the other issuer is %q, want done", got)
	}
	if n := w.facts.asks(pubDay, pubIssuers[1]); n != 1 {
		t.Errorf("the other issuer was asked %d times, want once", n)
	}
}

// covers: A2
func TestSourceSaysNoneTwiceSettles(t *testing.T) {
	t.Parallel()
	w := newPub(adEvening, "fundamentals")
	w.facts.fail(cwNoFacts{})
	subject := pubIssuers[0]

	w.boot(t)
	w.hours(t, 23)

	if n := w.facts.asks(pubDay, subject); n != 1 {
		t.Fatalf("asked %d times within 24 hours, want once", n)
	}
	w.hours(t, 1)
	if n := w.facts.asks(pubDay, subject); n != 2 {
		t.Fatalf("asked %d times after 24 hours, want twice", n)
	}
	if got := w.state(pubFacts+pullItems, subject, pubDay); got != workitem.StateConfirmedNone {
		t.Fatalf("item is %q, want confirmed_none", got)
	}
	w.hours(t, 96)
	w.boot(t)
	if n := w.facts.asks(pubDay, subject); n != 2 {
		t.Fatalf("asked %d times in all, want twice", n)
	}
}

// covers: A3
func TestLatestOnlyJobsNeverBackfill(t *testing.T) {
	t.Parallel()
	w := newPub(adEvening, "earnings_refresh")
	w.earnings.fail(errors.New("boom"))
	w.boot(t) // 12-24 fails
	w.earnings.fail(nil)
	asked, requests := len(w.earnings.calls()), len(w.queue.requests())

	w.clk.Advance(96 * time.Hour) // the process is down until the evening of 12-28, a Monday
	w.boot(t)
	w.hours(t, 6)

	if got := w.state(pubEarnings, pubIssuers[0], pubDay); got != workitem.StateGivenUp {
		t.Errorf("the item of 12-24 is %q, want given up", got)
	}
	for _, r := range w.queue.requests()[requests:] {
		if r.Day == string(pubDay) {
			t.Errorf("12-24 asked again: %+v", r)
		}
	}
	if got := w.state(pubEarnings, pubIssuers[0], "2026-12-28"); got != workitem.StateDone {
		t.Errorf("the item of 12-28 is %q, want done", got)
	}
	if n := len(w.earnings.calls()) - asked; n != 1 {
		t.Errorf("fetched %d times after the restart, want once", n)
	}
}

// covers: A4
func TestLatestOnlyRetriesTwiceSameDay(t *testing.T) {
	t.Parallel()
	w := newPub(adEvening, "earnings_refresh")
	w.earnings.fail(errors.New("boom"))

	w.boot(t)
	w.hours(t, 6) // 23:00 in New York: the day is not over
	w.boot(t)

	if n := len(w.earnings.calls()); n != 3 {
		t.Errorf("fetched %d times, want the run and two more", n)
	}
	if got := w.state(pubEarnings, pubIssuers[0], pubDay); got != workitem.StateGivenUp {
		t.Errorf("item is %q, want given up", got)
	}
}

// covers: A5
func TestSourceOutageUsesNoAttempt(t *testing.T) {
	t.Parallel()
	w := newPub(adEvening, "macro_events", "fundamentals")
	w.releases.fail(pubDown{})

	w.boot(t)

	if n := len(w.releases.calls()); n != 1 {
		t.Fatalf("the source that is down was asked %d times, want once for all its items", n)
	}
	if got := w.state(pubFacts+pullItems, pubIssuers[0], pubDay); got != workitem.StateDone {
		t.Errorf("the item of another source is %q, want done", got)
	}
	w.hours(t, 10) // more than the tries of an item
	for _, kind := range []string{"cpi", "gdp", "fomc"} {
		it := w.item(pubMacro, kind, pubDay)
		if it.Attempts != 0 || it.State == workitem.StateGivenUp {
			t.Errorf("%s is %q with %d attempts, want it open with none", kind, it.State, it.Attempts)
		}
	}
	if n := len(w.releases.calls()); n > 11 {
		t.Errorf("asked %d times in 10 hours of outage, want at most one an hour", n)
	}

	w.releases.fail(nil)
	w.hours(t, 2)

	for _, kind := range []string{"cpi", "gdp", "fomc"} {
		if got := w.state(pubMacro, kind, pubDay); got != workitem.StateDone {
			t.Errorf("%s is %q after the source is back, want done", kind, got)
		}
	}
}

// The earnings job runs behind its listed wrapper, which has to say which names the source did not answer for.
func TestSourceOutageUsesNoAttemptOfEarnings(t *testing.T) {
	t.Parallel()
	// covers: A5
	w := newPub(adEvening, "earnings_refresh")
	w.earnings.fail(pubDown{})

	w.boot(t)

	if it := w.item(pubEarnings, pubIssuers[0], pubDay); it.State != workitem.StatePending || it.Attempts != 0 {
		t.Errorf("item is %q with %d attempts, want pending with none", it.State, it.Attempts)
	}
}

const pubPayouts = "obs.dividend_expectation"

// A stock the broker did not answer for is not done, though the run of the job as a whole has no error.
func TestDividendWithoutAnswerIsTriedAgain(t *testing.T) {
	t.Parallel()
	// covers: A4
	w := newPub(adEvening, "dividend_capture")
	w.broker.failed = map[int64]bool{2: true}

	w.boot(t)

	if got := w.state(pubPayouts, pubIssuers[0], pubDay); got != workitem.StateDone {
		t.Errorf("the answered stock is %q, want done", got)
	}
	if got := w.state(pubPayouts, pubIssuers[1], pubDay); got != workitem.StateRetry {
		t.Errorf("the stock without an answer is %q, want retry", got)
	}
	w.hours(t, 6)
	if n := len(w.broker.calls()); n != 3 {
		t.Errorf("asked %d times, want the run and two more", n)
	}
}

func TestDividendBrokerOutageUsesNoAttempt(t *testing.T) {
	t.Parallel()
	// covers: A5
	w := newPub(adEvening, "dividend_capture")
	w.broker.fail(pubDown{})

	w.boot(t)

	for _, s := range pubIssuers {
		if it := w.item(pubPayouts, s, pubDay); it.State != workitem.StatePending || it.Attempts != 0 {
			t.Errorf("%s is %q with %d attempts, want pending with none", s, it.State, it.Attempts)
		}
	}
}

// fetches are the calls of every source of the world.
func (w *pubWorld) fetches() int {
	return len(w.facts.calls()) + len(w.filings.calls()) + len(w.releases.calls()) + len(w.earnings.calls()) +
		len(w.broker.calls())
}

var pubAll = []string{"fundamentals", "master_filings", "macro_events", "earnings_refresh", "dividend_capture"}

// covers: A6
func TestRestartPullsNothingForSettledPublications(t *testing.T) {
	t.Parallel()
	w := newPub(adEvening, pubAll...)
	w.boot(t)
	w.hours(t, 2)
	for dataset, subject := range map[string]string{pubFacts + pullItems: pubIssuers[0], pubFilings: "cik:0000000001",
		pubMacro: "cpi", pubEarnings: pubIssuers[0], pubPayouts: pubIssuers[1]} {
		if got := w.state(dataset, subject, pubDay); got != workitem.StateDone {
			t.Fatalf("%s %s is %q, want done", dataset, subject, got)
		}
	}
	fetched := w.fetches()

	w.boot(t)
	w.boot(t)

	if n := w.fetches() - fetched; n != 0 {
		t.Fatalf("fetched %d times after the restarts, want none", n)
	}
}

// covers: A8
func TestPublicationJobsNeverReachOldJudgement(t *testing.T) {
	t.Parallel()
	w := newPub(adEvening, pubAll...)
	w.old = &oldJudge{}
	w.facts.fail(errors.New("boom"))
	w.releases.fail(cwNoFacts{})

	w.boot(t)
	w.hours(t, 30)
	w.boot(t)

	if w.old.marks != 0 || w.old.gaps != 0 {
		t.Fatalf("the old judgement was read: marks %d times, gaps %d times", w.old.marks, w.old.gaps)
	}
	if w.state(pubFacts+pullItems, pubIssuers[0], pubDay) == "" {
		t.Fatal("no item of the run: the ledger judged nothing")
	}
}

// covers: A7
func TestPublicationItemsAdoptStoredData(t *testing.T) {
	t.Parallel()
	w := newPub(adEvening, pubAll...)
	// The process before the ledger has run every job of 12-24: the data and the records of its runs are there.
	old := newPub(adEvening, pubAll...)
	old.ledger, old.dates, old.noLedger = w.ledger, w.dates, true
	old.start(t)
	planner, ok := old.host.bf.(runner.DayPlanner)
	backfiller, also := old.host.bf.(runner.Backfiller)
	if !ok || !also {
		t.Fatal("the backfiller cannot plan and fill a day")
	}
	if err := planner.PlanDay(t.Context(), pubDay); err != nil {
		t.Fatal(err)
	}
	if _, err := backfiller.Backfill(t.Context(), pubDay, nil); err != nil {
		t.Fatal(err)
	}
	if old.fetches() == 0 {
		t.Fatal("the old process fetched nothing")
	}

	w.boot(t)
	w.hours(t, 2)

	if n := w.fetches(); n != 0 {
		t.Fatalf("fetched %d times, want none", n)
	}
	for dataset, subject := range map[string]string{pubFacts + pullItems: pubIssuers[0], pubFilings: "cik:0000000001",
		pubMacro: "cpi", pubEarnings: pubIssuers[0], pubPayouts: pubIssuers[1]} {
		if got := w.state(dataset, subject, pubDay); got != workitem.StateDone {
			t.Errorf("%s %s is %q, want done", dataset, subject, got)
		}
	}
}

// A run fetches what is published now, so an older failed item is not run after a newer one: it would put back an old
// view.
func TestLaterPublicationRunCoversOlderItems(t *testing.T) {
	t.Parallel()
	w := newPub(at(21, 22), "macro_events")
	w.releases.fail(errors.New("boom"))
	w.boot(t)
	w.hours(t, 6)  // three failures: the next try of 12-21 is a day later
	w.hours(t, 10) // 12-22 at 14:00, after the slot of that day
	w.releases.fail(nil)
	w.hours(t, 1)
	requests := len(w.queue.requests())

	w.hours(t, 40)

	if got := w.state(pubMacro, "cpi", "2026-12-21"); got != workitem.StateDone {
		t.Errorf("the item of 12-21 is %q, want done by the run of 12-22", got)
	}
	for _, r := range w.queue.requests()[requests:] {
		if r.Day == "2026-12-21" {
			t.Errorf("12-21 asked after 12-22: %+v", r)
		}
	}
}

// A plan of a listed job reads the list and the held names and keeps the job it built, so the verdict of a key does not
// plan again.
func TestPublicationVerdictsDoNotReplan(t *testing.T) {
	t.Parallel()
	w := newPub(adEvening, "earnings_refresh", "dividend_capture")
	w.boot(t)
	builds := w.builds.Load()

	for _, j := range w.host.jobs {
		ledgered, ok := j.(runner.Ledgered)
		if !ok {
			t.Fatalf("%s is not behind the ledger", j.ID())
		}
		dataset := map[string]string{"earnings_refresh": pubEarnings, "dividend_capture": pubPayouts}[j.ID()]
		for range 50 {
			v, err := ledgered.LedgerVerdict(t.Context(), pubDay,
				contracts.ExpectedKey{DatasetID: dataset, SubjectKey: pubIssuers[0]})
			if err != nil || v.State != runner.LedgerSettled {
				t.Fatalf("verdict of %s: %v %v, want settled", j.ID(), v, err)
			}
		}
	}

	if n := w.builds.Load() - builds; n != 0 {
		t.Errorf("planned %d times for the verdicts, want none", n)
	}
}

// covers: A3
func TestLatestOnlyJobsNeverBackfillNamesPastTheCapOfTheDay(t *testing.T) {
	t.Parallel()
	w := newPub(adEvening, "underlying_resolve")
	w.settler.pend(25)

	w.boot(t)
	w.hours(t, 3)
	w.boot(t)
	w.hours(t, 2)

	if n := len(w.gateway.calls()); n != 20 {
		t.Fatalf("asked %d names on 12-24, want the 20 of one run", n)
	}
	w.clk.Advance(96 * time.Hour) // 12-28, a Monday
	w.boot(t)
	w.hours(t, 2)
	if n := len(w.gateway.calls()); n != 25 {
		t.Errorf("asked %d names in all, want the other 5 on the next session", n)
	}
}

// The other latest-only jobs differ: a slot before the open, two calendars in one run, a plan that changes with what is
// pending, and a day that ends in Tokyo.
func TestLatestOnlyJobsNeverBackfillWhateverTheirPlan(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		job, dataset, subject string
		start                 time.Time
		calls                 func(w *pubWorld) *pubCalls
	}{
		"calendar_refresh": {"calendar_refresh", "master.session_day", "XNYS", adEvening,
			func(w *pubWorld) *pubCalls { return &w.sessions.pubCalls }},
		"calendar_hours_us": {"calendar_hours_us", "master.session_hours_notice", "XNYS", adEvening,
			func(w *pubWorld) *pubCalls { return &w.gateway.pubCalls }},
		"underlying_resolve": {"underlying_resolve", "settings.underlying", "US:N100", adEvening,
			func(w *pubWorld) *pubCalls { return &w.gateway.pubCalls }},
		"earnings_refresh_jp": {"earnings_refresh_jp", pubEarnings, pubIssuers[0], at(24, 8),
			func(w *pubWorld) *pubCalls { return &w.earnings.pubCalls }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newPub(tc.start, tc.job)
			w.cal = adTokyo{wlHolidays{holiday: adHoliday}}
			w.settler.pend(1)
			source := tc.calls(w)
			source.fail(errors.New("boom"))
			w.boot(t)
			if len(source.calls()) == 0 {
				t.Fatal("not asked on 12-24")
			}
			source.fail(nil)
			requests := len(w.queue.requests())

			w.clk.Advance(96 * time.Hour) // 12-28, a Monday
			w.boot(t)
			w.hours(t, 6)

			if got := w.state(tc.dataset, tc.subject, pubDay); got != workitem.StateGivenUp {
				t.Errorf("the item of 12-24 is %q, want given up", got)
			}
			for _, r := range w.queue.requests()[requests:] {
				if r.Day == string(pubDay) {
					t.Errorf("12-24 asked again: %+v", r)
				}
			}
			if got := w.state(tc.dataset, tc.subject, "2026-12-28"); got != workitem.StateDone {
				t.Errorf("the item of 12-28 is %q, want done", got)
			}
		})
	}
}
