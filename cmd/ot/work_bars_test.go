package main

import (
	"context"
	"encoding/csv"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/sources"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

func TestRestartAsksNoBarsWhenComplete(t *testing.T) {
	t.Parallel()
	// covers: A1
	w := newBW(t, nil)
	for range 2 {
		w.start(t)
		w.turn(t)
		// Every path ends in a run of the job, as the check after a restart does.
		for _, subject := range []string{fwSubject(fwConID), "stock:SPY", "index:SPX"} {
			w.run(t, "bars_refresh", fwDue, barsDataset, subject)
		}
		w.run(t, "fx_refresh", fwDue, fxDataset, "USDJPY")
		w.later(t, time.Hour)
	}

	if got := w.source.asked(); len(got) != 0 {
		t.Fatalf("the sources were asked %v", got)
	}
	if got := w.requestLines(); len(got) != 0 {
		t.Fatalf("requests %v", got)
	}
}

func TestOneMissingBarAsksOneSubject(t *testing.T) {
	t.Parallel()
	// covers: A2
	lacking := fwSubject(fwConID + 2)
	w := newBW(t, wlWithout(lacking, fwDue))
	if len(w.ids) != 85 {
		t.Fatalf("%d subjects", len(w.ids))
	}
	w.start(t)
	w.turn(t)

	if got, want := w.requestLines(), []string{"bars_refresh " + string(fwDue) + " " + lacking}; !slices.Equal(got, want) {
		t.Fatalf("requests %v, want %v", got, want)
	}
	if got, want := w.source.asked(), []string{"yf " + w.symbol(lacking) + " 2026-12-22 " + string(fwDue)}; !slices.Equal(got, want) {
		t.Fatalf("asked %v, want %v", got, want)
	}
}

func TestConsecutiveMissingBarsAreOneRequest(t *testing.T) {
	t.Parallel()
	// covers: A3
	days := []contracts.Day{"2026-12-16", "2026-12-17", "2026-12-18"}
	for name, c := range map[string]struct{ job, dataset, subject string }{
		"bars": {"bars_refresh", barsDataset, fwSubject(fwConID)},
		"fx":   {"fx_refresh", fxDataset, "USDJPY"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newBW(t, func(s string, d contracts.Day) bool { return s == c.subject && slices.Contains(days, d) })
			w.start(t)
			w.turn(t)

			if got, want := w.requestLines(), []string{c.job + " 2026-12-18 " + c.subject}; !slices.Equal(got, want) {
				t.Fatalf("requests %v, want %v", got, want)
			}
			for _, d := range days {
				if it := w.items.of(c.dataset, c.subject, d); it.State != workitem.StateDone {
					t.Errorf("item of %s %+v, want done", d, it)
				}
			}
		})
	}
}

// The intraday refresh stores a rate of today before the close: the daily run after it still asks the source.
func TestDailyRateRunNotHeldByAnIntradayRate(t *testing.T) {
	t.Parallel()
	w := newBW(t, nil)
	w.start(t)
	w.turn(t)
	today := contracts.Day("2026-12-24")
	w.store.seedRates(today)
	w.clk.Advance(10 * time.Hour)

	w.run(t, "fx_refresh", today, fxDataset, "USDJPY")

	if got := w.source.asked(); !slices.Equal(got, []string{"ib USD"}) {
		t.Fatalf("asked %v, want the daily rate", got)
	}
}

func TestNewStockHasOneHistoryItem(t *testing.T) {
	t.Parallel()
	// covers: A4
	w := newBW(t, nil)
	added := w.watch()
	w.start(t)
	w.turn(t)
	w.later(t, time.Hour)

	if got, want := w.requestLines(), []string{"bars_refresh " + string(fwDue) + " " + added}; !slices.Equal(got, want) {
		t.Fatalf("requests %v, want %v", got, want)
	}
	if got, want := w.source.asked(), []string{"yf " + w.symbol(added) + " 1900-01-01 " + string(fwDue)}; !slices.Equal(got, want) {
		t.Fatalf("asked %v, want %v", got, want)
	}
	if got, want := w.keys(added), []string{bwHistory + " " + string(bwStart) + " done"}; !slices.Equal(got, want) {
		t.Fatalf("items %v, want %v", got, want)
	}
	if got := w.store.barDays(w.ids[added]); len(got) == 0 || got[len(got)-1] != fwDue {
		t.Fatalf("bars %v", got)
	}
}

func TestBarGivesUpAfterFourthFailure(t *testing.T) {
	t.Parallel()
	// covers: A6
	lacking := fwSubject(fwConID)
	w := newBW(t, wlWithout(lacking, fwDue))
	w.cal.last = fwDue
	w.source.down[w.symbol(lacking)] = true
	w.start(t)
	w.turn(t)
	for _, wait := range []time.Duration{time.Hour, 4 * time.Hour, 24 * time.Hour} {
		w.later(t, wait)
	}
	it := w.items.of(barsDataset, lacking, fwDue)
	if it.State != workitem.StateGivenUp || it.Attempts != 4 {
		t.Fatalf("item %+v, want given up after four failures", it)
	}
	asked, requested := len(w.source.asked()), len(w.requestLines())
	if requested != 4 {
		t.Fatalf("%d requests, want 4: %v", requested, w.requestLines())
	}

	w.later(t, 48*time.Hour)
	w.start(t)
	w.turn(t)
	w.run(t, "bars_refresh", fwDue, barsDataset, lacking)

	if got := w.source.asked(); len(got) != asked {
		t.Fatalf("asked again: %v", got[asked:])
	}
	if got := w.requestLines(); len(got) != requested {
		t.Fatalf("requested again: %v", got[requested:])
	}
}

// pulls are the whole-history pulls the source was asked for.
func (w *bwWorld) pulls() []string {
	var out []string
	for _, c := range w.source.asked() {
		if strings.Contains(c, " "+string(firstBarDay)+" ") {
			out = append(out, c)
		}
	}
	return out
}

func TestSplitRefetchesHistoryOnce(t *testing.T) {
	t.Parallel()
	// covers: A5
	const splitDay = contracts.Day("2026-12-24")
	for name, fails := range map[string]int{"pulled at once": 0, "pulled after a failure": 1} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			split := fwSubject(fwConID)
			w := newBW(t, nil)
			symbol := w.symbol(split)
			w.source.actions = []sources.RefAction{{Pair: sources.BarPair{Symbol: symbol, Currency: "USD"}, Day: splitDay, Kind: "split"}}
			w.source.failFull = fails
			w.start(t)
			w.turn(t)
			w.later(t, 13*time.Hour) // the close of the day of the split is three hours past
			w.later(t, time.Hour)
			w.later(t, time.Hour)

			want := slices.Repeat([]string{"yf " + symbol + " 1900-01-01 " + string(splitDay)}, fails+1)
			if got := w.pulls(); !slices.Equal(got, want) {
				t.Fatalf("whole-history pulls %v, want %v", got, want)
			}
			if it := w.items.of(bwHistory, split, splitDay); it.State != workitem.StateDone {
				t.Fatalf("history item %+v, want done", it)
			}

			w.start(t)
			w.turn(t)
			w.later(t, 48*time.Hour)

			if got := w.pulls(); !slices.Equal(got, want) {
				t.Fatalf("pulled again: %v", got)
			}
		})
	}
}

// A stock listed after the start of the contract has no day before its first bar: its history request is all.
func TestNewStockHasOneHistoryItemWhenListedAfterTheStart(t *testing.T) {
	t.Parallel()
	// covers: A4
	const listed = contracts.Day("2026-12-10")
	w := newBW(t, nil)
	w.cal.last = fwDue
	w.source.first = listed
	added := w.watch()
	w.start(t)
	w.turn(t)
	for _, wait := range []time.Duration{time.Hour, 4 * time.Hour, 24 * time.Hour} {
		w.later(t, wait)
	}

	if got, want := w.requestLines(), []string{"bars_refresh " + string(fwDue) + " " + added}; !slices.Equal(got, want) {
		t.Fatalf("requests %v, want %v", got, want)
	}
	if got, want := w.keys(added), []string{bwHistory + " " + string(bwStart) + " done"}; !slices.Equal(got, want) {
		t.Fatalf("items %v, want %v", got, want)
	}
	if got := w.store.barDays(w.ids[added]); len(got) == 0 || got[0] != listed {
		t.Fatalf("bars %v", got)
	}
}

// A run for a day before the split cannot have pulled what the split changed: it does not close the pull.
func TestRunBeforeASplitDoesNotCloseItsPull(t *testing.T) {
	t.Parallel()
	// covers: A5
	const splitDay = contracts.Day("2026-12-24")
	split := fwSubject(fwConID)
	w := newBW(t, nil)
	w.source.actions = []sources.RefAction{{Pair: sources.BarPair{Symbol: w.symbol(split), Currency: "USD"}, Day: splitDay, Kind: "split"}}
	w.source.failFull = 1
	w.start(t)
	w.turn(t)
	w.later(t, 13*time.Hour) // the split is found and its pull fails

	byHand := context.WithValue(t.Context(), manualRunKey{}, true)
	res := w.jobs["bars_refresh"].Run(byHand, "2026-12-17", []contracts.ExpectedKey{{DatasetID: barsDataset, SubjectKey: split}})
	if res.Err != nil {
		t.Fatalf("run of the older day: %v", res.Err)
	}

	if it := w.items.of(bwHistory, split, splitDay); it.State != workitem.StateRetry {
		t.Fatalf("history item %+v, want still to be pulled", it)
	}
}

// gatewayDown is the error of the bar client while the gateway answers UNAVAILABLE, with the text a run recorded.
type gatewayDown string

func (e gatewayDown) Error() string           { return string(e) }
func (gatewayDown) Kind() contracts.ErrorKind { return contracts.Retryable }
func (gatewayDown) SourceDown() bool          { return true }

// recordedBarFailure is the dataset, subject, day and error of the bar run in the captured run ledger.
func recordedBarFailure(t *testing.T) (dataset, subject string, day contracts.Day, text string) {
	t.Helper()
	f, err := os.Open("testdata/capture_run_bar_unavailable.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	r := csv.NewReader(f)
	r.Comma = '\t'
	rows, err := r.ReadAll()
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows %v: %v", rows, err)
	}
	row := map[string]string{}
	for i, name := range rows[0] {
		row[name] = rows[1][i]
	}
	return row["dataset_id"], row["subject_key"], contracts.Day(row["session_day"]), row["e"]
}

// An outage of the gateway says nothing of the bar: it is not counted towards giving up, and the bar is filled once
// the gateway is back.
func TestGatewayOutageDoesNotGiveUpABar(t *testing.T) {
	t.Parallel()
	dataset, subject, day, text := recordedBarFailure(t)
	// The job waits a minute before it retries a history call: the bubble's clock passes it at once.
	synctest.Test(t, func(t *testing.T) {
		w := newBW(t, func(s string, d contracts.Day) bool { return s == subject && d == day })
		w.cal.last = day
		symbol := strings.TrimPrefix(subject, "index:")
		w.source.outage[symbol] = gatewayDown(text)
		w.start(t)
		w.turn(t)
		for range 6 {
			w.later(t, 24*time.Hour)
		}

		if n := len(w.source.asked()); n < 4 {
			t.Fatalf("asked %d times, want more than the give-up limit", n)
		}
		if it := w.items.of(dataset, subject, day); it.State == workitem.StateGivenUp || it.Attempts != 0 {
			t.Fatalf("item %+v, want open with no failure counted", it)
		}

		delete(w.source.outage, symbol)
		w.later(t, time.Hour)

		if it := w.items.of(dataset, subject, day); it.State != workitem.StateDone {
			t.Fatalf("item %+v, want done", it)
		}
		if got := w.store.barDays(w.ids[subject]); !slices.Contains(got, day) {
			t.Fatalf("bars %v", got)
		}
	})
}
