package main

import (
	"context"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
	"github.com/andrewrong/optdesk/internal/store/mark"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// adEvening is the evening of 12-24 in New York (17:00), after the account job's slot of 16:30.
var adEvening = time.Date(2026, 12, 24, 22, 0, 0, 0, time.UTC)

func at(day, hour int) time.Time { return time.Date(2026, 12, day, hour, 0, 0, 0, time.UTC) }

func TestAccountSnapshotRetriesHourlyAtMostThree(t *testing.T) {
	t.Parallel()
	// covers: A1
	w := newAD(adEvening)
	w.only = []string{"account_capture"}
	w.gateway.down = true

	w.boot(t)
	w.hours(t, 8)
	w.boot(t) // a restart asks no more

	want := []time.Time{adEvening, adEvening.Add(time.Hour), adEvening.Add(2 * time.Hour)}
	if got := w.gateway.asked(); !slices.Equal(got, want) {
		t.Fatalf("account asked at %v, want %v", got, want)
	}
	if it := w.item(adDataset, "daily", "2026-12-24"); it.State != workitem.StateGivenUp || it.SourceReply == "" {
		t.Fatalf("item %+v, want given up with the reason", it)
	}
}

func TestStatementSettlesAccountSnapshotItem(t *testing.T) {
	t.Parallel()
	// covers: A2
	w := newAD(adEvening)
	w.only = []string{"account_capture", "statement_capture"}
	w.gateway.down = true
	w.boot(t)
	w.hours(t, 8)
	if it := w.item(adDataset, "daily", "2026-12-24"); it.State != workitem.StateGivenUp {
		t.Fatalf("item %+v, want given up at the end of the day", it)
	}
	for _, a := range adStatementAliases {
		w.sections.statement(a, "2026-12-24")
	}

	w.hours(t, 12) // the statement of 12-24 is due at 11:00 on 12-25

	if it := w.item(adDataset, "daily", "2026-12-24"); it.State != workitem.StateDone {
		t.Fatalf("account item %+v, want done by the statement", it)
	}
	if n := len(w.gateway.asked()); n != 3 {
		t.Fatalf("account asked %d times, want 3", n)
	}
}

func TestSettledStatementIsNeverAskedAgain(t *testing.T) {
	t.Parallel()
	// covers: A3
	w := newAD(at(25, 12)) // the statement and the trades of 12-24 are due
	w.only = []string{"option_ledger", "statement_capture"}
	for _, a := range adStatementAliases {
		w.sections.statement(a, "2026-12-24")
	}

	w.boot(t)

	if got := w.states(adTrades, "2026-12-24", adStatementAliases...); got != "daughter=done mine=done wife=done" {
		t.Fatalf("trade items %s", got)
	}
	if got := w.states(adDataset, "2026-12-24", adStatementAliases...); got != "daughter=done mine=done wife=done" {
		t.Fatalf("statement items %s", got)
	}
	fetched, requests := len(w.flex.asked()), len(w.queue.requests())
	if fetched == 0 {
		t.Fatal("the trades were never fetched")
	}
	w.boot(t)
	w.hours(t, 30)
	w.boot(t)
	if n := len(w.flex.asked()); n != fetched {
		t.Fatalf("Flex asked %d times after %d", n, fetched)
	}
	if got := w.queue.requests()[requests:]; len(got) != 0 {
		t.Fatalf("requests after the items are done: %+v", got)
	}
}

func TestStatementSettlesAccountSnapshotItemOfOneRound(t *testing.T) {
	t.Parallel()
	// covers: A2
	due := at(25, 11) // the trades and the statement of 12-24 are due
	for name, readyAfter := range map[string]int{"first boot": 0, "last retry": 29} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newAD(due)
			w.only = []string{"option_ledger", "statement_capture"}
			w.flexStores()
			w.flex.answer(readyAfter == 0)

			w.boot(t)
			if readyAfter > 0 {
				w.hours(t, readyAfter-1)
				w.flex.answer(true)
				w.hours(t, 1)
			}

			done := "daughter=done mine=done wife=done"
			if got := w.states(adTrades, "2026-12-24", adStatementAliases...); got != done {
				t.Errorf("trade items %s", got)
			}
			if got := w.states(adDataset, "2026-12-24", adStatementAliases...); got != done {
				t.Errorf("statement items %s", got)
			}
		})
	}
}

func TestStatementSettlesAccountSnapshotItemWhileTradesAreFetched(t *testing.T) {
	t.Parallel()
	// covers: A2
	due := at(25, 11) // the trades and the statement of 12-24 are due
	for name, readyAfter := range map[string]int{"first boot": 0, "last retry": 29} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newAD(due)
			w.only = []string{"option_ledger", "statement_capture"}
			w.flexStores()
			w.flex.answer(readyAfter == 0)

			if readyAfter > 0 {
				w.boot(t)
				w.hours(t, readyAfter-1)
				w.flex.answer(true)
				w.clk.Advance(time.Hour)
			} else {
				w.start(t)
			}
			w.claimWhileFlexIsSlow(t)

			done := "daughter=done mine=done wife=done"
			if got := w.states(adTrades, "2026-12-24", adStatementAliases...); got != done {
				t.Errorf("trade items %s", got)
			}
			if got := w.states(adDataset, "2026-12-24", adStatementAliases...); got != done {
				t.Errorf("statement items %s", got)
			}
		})
	}
}

func TestStatementNotReadyBacksOff(t *testing.T) {
	t.Parallel()
	// covers: A4
	due := at(25, 11) // 14 hours after the close of 12-24, the later of the two slots
	w := newAD(due)
	w.only = []string{"option_ledger", "statement_capture"}
	w.flex.notReady = true

	w.boot(t)
	w.hours(t, 48)
	w.boot(t)

	// Three aliases share one login: each round asks once for each.
	var rounds []time.Time
	for _, at := range w.flex.asked() {
		if len(rounds) == 0 || !rounds[len(rounds)-1].Equal(at) {
			rounds = append(rounds, at)
		}
	}
	want := []time.Time{due, due.Add(time.Hour), due.Add(5 * time.Hour), due.Add(29 * time.Hour)}
	if !slices.Equal(rounds, want) {
		t.Fatalf("Flex asked at %v, want %v", rounds, want)
	}
	given := "daughter=given_up mine=given_up wife=given_up"
	if got := w.states(adTrades, "2026-12-24", adStatementAliases...); got != given {
		t.Fatalf("trade items %s", got)
	}
	if got := w.states(adDataset, "2026-12-24", "daughter", "wife"); got != "daughter=given_up wife=given_up" {
		t.Fatalf("statement items %s", got)
	}
	sender := &textSender{}
	guNotifier(w.items, &memSent{}, sender, nil).pass(t.Context())
	if len(sender.texts) != 1 || !strings.Contains(sender.texts[0], "期权账本") {
		t.Fatalf("messages %q, want one alert naming the option ledger", sender.texts)
	}
}

func TestNoAccountItemOnHoliday(t *testing.T) {
	t.Parallel()
	// covers: A5
	w := newAD(adEvening)
	w.only = []string{"account_capture", "position_marks"}
	w.boot(t)

	w.hours(t, 4*24) // to the evening of Monday 12-28

	for _, ds := range []string{adDataset, adMarks} {
		for _, day := range []contracts.Day{"2026-12-24", "2026-12-28"} {
			if it := w.item(ds, "daily", day); it.State != workitem.StateDone {
				t.Errorf("%s of %s: %+v, want done", ds, day, it)
			}
		}
		for _, day := range []contracts.Day{adHoliday, "2026-12-26", "2026-12-27"} {
			if it := w.item(ds, "daily", day); it.State != "" {
				t.Errorf("%s of %s: %+v, want no item", ds, day, it)
			}
		}
	}
	if n := len(w.gateway.asked()); n != 2 {
		t.Errorf("account asked %d times, want once for each of the two sessions", n)
	}
}

// capturedRuns are the rows of the captured pull records.
func capturedRuns(t *testing.T) [][]string {
	t.Helper()
	raw, err := os.ReadFile("testdata/account_capture_runs_1225.txt")
	if err != nil {
		t.Fatal(err)
	}
	var out [][]string
	for line := range strings.SplitSeq(string(raw), "\n") {
		if f := strings.Split(line, "\t"); len(f) == 10 && f[0] != "dataset_id" {
			out = append(out, f)
		}
	}
	return out
}

// storeCaptured stores what the captured runs of 12-24 and 12-25 brought.
func (w *adWorld) storeCaptured(t *testing.T) {
	t.Helper()
	for _, r := range capturedRuns(t) {
		dataset, subject, day := r[0], r[1], contracts.Day(r[2])
		returned, err := strconv.Atoi(r[5])
		if err != nil {
			t.Fatal(err)
		}
		usable, err := strconv.Atoi(r[6])
		if err != nil {
			t.Fatal(err)
		}
		if day < "2026-12-24" || returned == 0 {
			continue
		}
		switch {
		case dataset == adDataset && subject == "daily":
			w.data.capture(t, "mine", day, "daily", 0)
		case dataset == adDataset:
			w.data.capture(t, "daughter", day, subject, 0)
			w.data.capture(t, "wife", day, subject, 0)
		case dataset == adMarks:
			// returned positions, of which usable have a price
			w.data.capture(t, "mine", day, "positions", returned)
			for i := range returned {
				m := mark.PositionMark{CaptureID: "mine:" + string(day) + ":positions", Alias: "mine",
					SessionDay: string(day), ConID: int64(i + 1), Attempt: 1, Currency: "USD", Basis: mark.BasisNone}
				if i < usable {
					m.Basis, m.Price = mark.BasisClose, "1"
				}
				if err := w.data.WriteMarks(t.Context(), []mark.PositionMark{m}); err != nil {
					t.Fatal(err)
				}
			}
		case dataset == adTrades:
			// Every row of the run was unchanged (usable 0): the fetch itself is what is stored.
			if _, err := w.trades.RecordFlexFetch(context.Background(), store.FlexFetchRecord{Login: "home",
				QueryID: "1", LastDay: day, Status: "ok"}, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestAccountItemsAdoptStoredData(t *testing.T) {
	t.Parallel()
	// covers: A7
	w := newAD(at(25, 12))
	w.storeCaptured(t)

	w.boot(t)
	w.hours(t, 6)
	w.boot(t)

	if got := w.states(adDataset, "2026-12-24", "daily", "daughter", "mine", "wife"); got !=
		"daily=done daughter=done mine=done wife=done" {
		t.Errorf("account items %s", got)
	}
	if got := w.states(adMarks, "2026-12-24", "daily"); got != "daily=done" {
		t.Errorf("mark items %s", got)
	}
	if got := w.states(adTrades, "2026-12-24", adStatementAliases...); got != "daughter=done mine=done wife=done" {
		t.Errorf("trade items %s", got)
	}
	if len(w.gateway.asked()) != 0 || w.gateway.quotes != 0 || len(w.flex.asked()) != 0 {
		t.Errorf("asked again: account %d, quotes %d, Flex %d", len(w.gateway.asked()), w.gateway.quotes,
			len(w.flex.asked()))
	}
}

func TestAccountJobsNeverReachOldJudgement(t *testing.T) {
	t.Parallel()
	// covers: A8
	w := newAD(adEvening)
	old := &oldJudge{}
	w.old = old
	w.gateway.down = true
	w.flex.notReady = true
	w.start(t)
	cs, ids, err := catchUpContractCalendars(t.Context(), w.host.log, w.cal, nil)
	if err != nil {
		t.Fatal(err)
	}
	// The old catch-up pass is on, and the store lacks every past day of its account contract.
	w.host.setContractPass(contractPass{contracts: cs, calendars: ids, obs: w.data, gaps: &cgLedger{clk: w.clk},
		sessions: w.cal})

	w.check(t)
	w.hours(t, 48)
	w.check(t)

	if marks, gaps := old.reads(); marks != 0 || gaps != 0 {
		t.Errorf("old judgement read: %d marks, %d gaps", marks, gaps)
	}
	for _, r := range w.queue.requests() {
		if r.Scope != passScope && r.JobID != "bars_refresh" && r.JobID != "fx_refresh" {
			t.Errorf("request outside the ledger: %+v", r)
		}
	}
	if len(w.queue.requests()) == 0 {
		t.Error("the ledger asked for nothing")
	}
}

func TestRetryOfAGivenUpStatementItemRunsIt(t *testing.T) {
	t.Parallel()
	// covers: A2
	w := newAD(at(25, 11))
	w.only = []string{"statement_capture"}
	w.boot(t)
	w.hours(t, 32)
	if it := w.item(adDataset, "daughter", "2026-12-24"); it.State != workitem.StateGivenUp {
		t.Fatalf("item %+v, want given up", it)
	}
	for _, a := range adStatementAliases {
		w.sections.statement(a, "2026-12-24")
	}

	// The data health page asks for the item by its name.
	if _, err := w.queue.Enqueue(t.Context(), jobrequest.Request{JobID: "statement_capture", Day: "2026-12-24",
		Scope: retryScope, Subjects: []string{"daughter"}}); err != nil {
		t.Fatal(err)
	}
	w.turn(t)

	if it := w.item(adDataset, "daughter", "2026-12-24"); it.State != workitem.StateDone {
		t.Fatalf("item %+v, want done by the retry", it)
	}
}

func TestTokyoMarksRunThoughTheyShareTheKeyOfTheUSOnes(t *testing.T) {
	t.Parallel()
	// covers: A1
	w := newAD(at(24, 8)) // past the Tokyo slot of 07:10 UTC, before the New York one
	w.tokyo, w.only = true, []string{"position_marks", "position_marks_jp"}
	w.cal = adTokyo{wlHolidays{holiday: adHoliday}}
	if err := w.data.WriteCapture(t.Context(), store.Capture{ID: "mine:2026-12-24:x", Alias: "mine",
		SessionDay: "2026-12-24", Positions: []store.Position{{Symbol: "7203", SecType: "stock", Exchange: "TSEJ",
			Currency: "JPY", Multiplier: "1", ConID: 9, Quantity: "100", AvgCost: "1"}}}); err != nil {
		t.Fatal(err)
	}

	w.boot(t)
	w.hours(t, 2)

	if it := w.item(adMarks+jpItems, "daily", "2026-12-24"); it.State != workitem.StateDone || w.gateway.quotes == 0 {
		t.Fatalf("Tokyo item %+v after %d quotes, want marked", it, w.gateway.quotes)
	}
}
