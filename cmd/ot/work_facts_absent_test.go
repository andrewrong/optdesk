package main

import (
	"context"
	"errors"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// The facts of a company no job fetches are not to come: the figures that read them are computed without.

// faCaptured is when the samples of testdata were captured.
var faCaptured = time.Date(2026, 12, 26, 7, 32, 57, 0, time.UTC)

// faTable is the rows of a tab separated sample, without its header.
func faTable(t *testing.T, name string) [][]string {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var out [][]string
	for _, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n")[1:] {
		out = append(out, strings.Split(line, "\t"))
	}
	return out
}

func faEntry(issuer, market, symbol string) jobs.WatchEntry {
	return jobs.WatchEntry{Issuer: issuer, Market: market, Contract: broker.Contract{Symbol: symbol}}
}

// faParked are the parked items of the sample.
func faParked(t *testing.T) []workitem.Item {
	t.Helper()
	var out []workitem.Item
	for _, row := range faTable(t, "facts_parked_edinet.txt") {
		next, err := time.Parse("2006-01-02 15:04:05-07", row[4])
		if err != nil {
			t.Fatal(err)
		}
		if next.Year() != waitingAt.Year() {
			t.Fatalf("sample row %v is not parked", row)
		}
		out = append(out, workitem.Item{DatasetID: readingsDataset, SubjectKey: row[0], Day: contracts.Day(row[1]),
			State: workitem.State(row[2]), NextTryAt: waitingAt})
	}
	return out
}

// faParkedWorld is a ledger that holds the parked items of the sample, of Japanese companies no job fetches.
func faParkedWorld(t *testing.T) (*cwWorld, []workitem.Item) {
	t.Helper()
	items := faParked(t)
	w := newCW(t, nil)
	w.clk = clockwork.NewFakeClockAt(faCaptured)
	w.queue = &fwQueue{cgPoster{clk: w.clk}}
	w.facts = &cwFacts{}
	var seen []string
	for _, it := range items {
		symbol := it.SubjectKey[strings.LastIndex(it.SubjectKey, "|")+1:]
		if !slices.Contains(seen, symbol) {
			seen = append(seen, symbol)
			w.facts.entries = append(w.facts.entries, faEntry("edinet:E"+symbol, "JP", symbol))
		}
		w.settle(t, it)
	}
	return w, items
}

func faAbsent(t *testing.T, w *cwWorld, it workitem.Item) {
	t.Helper()
	got := w.items.of(it.DatasetID, it.SubjectKey, it.Day)
	if got.State != workitem.StateDone {
		t.Fatalf("item %+v, want done", got)
	}
	parts := strings.Split(it.SubjectKey, "|")
	rows, err := w.store.LatestReadings(t.Context(), parts[0], parts[1], parts[2], it.Day, it.Day)
	if err != nil || len(rows) != 1 {
		t.Fatalf("readings of %s on %s: %v, %v", it.SubjectKey, it.Day, rows, err)
	}
	if state := readingParam(rows[0], "input_state"); state != "absent" {
		t.Fatalf("input_state of %s on %s is %q, want absent", it.SubjectKey, it.Day, state)
	}
}

func TestUnplannedFactsCountAsAbsent(t *testing.T) {
	t.Parallel()
	// covers: A1
	// The facts job has fetched companies of one kind only, and the valuation of 8058 waited for another.
	planned := faTable(t, "facts_pulled_prefixes.txt")[0][0] + ":0000000001"
	found := regexp.MustCompile(`edinet:E\d+`).FindString(faTable(t, "facts_waiting_8058.txt")[0][4])
	w := newCW(t, nil)
	w.facts = &cwFacts{down: true, entries: []jobs.WatchEntry{faEntry(planned, "US", "S1"), faEntry(found, "JP", "8058")}}
	w.start(t)

	w.compute(t, cwKey(cwBand, "8058"))
	w.compute(t, cwKey(cwBand, "S1"))

	faAbsent(t, w, workitem.Item{DatasetID: readingsDataset, SubjectKey: cwKey(cwBand, "8058").SubjectKey, Day: wlDay})
	if it := w.item(cwKey(cwBand, "S1")); it.State != workitem.StatePending || !it.NextTryAt.Equal(waitingAt) {
		t.Fatalf("item %+v, want waiting for the facts the job fetches", it)
	}
}

func TestParkedOnUnplannedFactsReleasedOnce(t *testing.T) {
	t.Parallel()
	// covers: A2
	w, items := faParkedWorld(t)

	w.boot(t)

	for _, it := range items {
		faAbsent(t, w, it)
	}
	requests := len(w.queue.requests())
	w.clk.Advance(workEvery)
	w.turn(t)
	if asked := w.computeRequests(requests); len(asked) != 0 {
		t.Fatalf("asked again %v", asked)
	}
}

func TestFactsJobMissingKeepsWaiting(t *testing.T) {
	t.Parallel()
	w, items := faParkedWorld(t)
	w.facts.noJob = true

	w.boot(t)
	w.compute(t, cwKey(cwBand, "8058"))

	for _, it := range append(items, workitem.Item{DatasetID: readingsDataset, SubjectKey: cwKey(cwBand, "8058").SubjectKey, Day: wlDay}) {
		got := w.items.of(it.DatasetID, it.SubjectKey, it.Day)
		if got.State != workitem.StatePending || !got.NextTryAt.Equal(waitingAt) {
			t.Fatalf("item %+v, want still waiting", got)
		}
	}
}

// faPastWorld has the item of a day before the first fact of the company parked.
func faPastWorld(t *testing.T) (*cwWorld, workitem.Item) {
	t.Helper()
	past := workitem.Item{DatasetID: readingsDataset, SubjectKey: cwKey(cwBand, "S1").SubjectKey, Day: "2026-12-22",
		State: workitem.StatePending, NextTryAt: waitingAt}
	w := newCW(t, nil)
	w.facts = &cwFacts{down: true, published: []contracts.FundamentalFact{{Concept: "Revenues", DocID: "d1", Value: "10",
		Filed: cwSerial(wlDay)}}}
	w.settle(t, past)
	w.boot(t)
	return w, past
}

func TestNoFactFiledByPastDayIsAbsent(t *testing.T) {
	t.Parallel()
	// covers: A4
	w, past := faPastWorld(t)
	w.facts.down = false

	w.pullFacts(t)

	faAbsent(t, w, past)
	requests := len(w.queue.requests())
	w.clk.Advance(workEvery)
	w.turn(t)
	if asked := w.computeRequests(requests); len(asked) != 0 {
		t.Fatalf("asked again %v", asked)
	}
}

func TestFailedFactsPullIsNotAbsent(t *testing.T) {
	t.Parallel()
	w, past := faPastWorld(t)

	w.pullFacts(t)
	w.jobs[cwJob].Run(t.Context(), past.Day, []contracts.ExpectedKey{cwKey(cwBand, "S1")})

	got := w.items.of(past.DatasetID, past.SubjectKey, past.Day)
	if got.State != workitem.StatePending || !got.NextTryAt.Equal(waitingAt) {
		t.Fatalf("item %+v, want still waiting for the facts", got)
	}
}

func TestRestartDoesNotRecomputeAbsentFacts(t *testing.T) {
	t.Parallel()
	// covers: A6
	w, items := faParkedWorld(t)
	w.boot(t)
	for _, it := range items {
		faAbsent(t, w, it)
	}
	written, requests := len(w.store.written()), len(w.queue.requests())

	w.boot(t)
	w.clk.Advance(workEvery)
	w.turn(t)

	if n := len(w.store.written()) - written; n != 0 {
		t.Fatalf("%d readings written after the restart", n)
	}
	if asked := w.computeRequests(requests); len(asked) != 0 {
		t.Fatalf("asked after the restart: %v", asked)
	}
}

func TestUnplannedFactsCountAsAbsentNotWhenPulledDuringTheRun(t *testing.T) {
	t.Parallel()
	// covers: A1
	// The pull stores the facts and settles after the figure has read none.
	w := newCW(t, nil)
	w.facts = &cwFacts{down: true, published: []contracts.FundamentalFact{{Concept: "Revenues", DocID: "d1", Value: "10",
		Filed: cwSerial("2026-02-01")}}}
	w.boot(t)
	w.facts.down = false
	w.facts.onRead = func() {
		w.clk.Advance(time.Hour) // the retry of the failed pull of the start
		w.jobs[jobFundamentals].Run(t.Context(), wlDay,
			[]contracts.ExpectedKey{{DatasetID: factsDataset, SubjectKey: cwIssuer}})
	}

	w.compute(t, cwKey(cwBand, "S1"))
	w.turn(t)

	rows, err := w.store.LatestReadings(t.Context(), cwBand, "underlying", "S1", wlDay, wlDay)
	if err != nil || len(rows) != 1 {
		t.Fatalf("readings: %v, %v", rows, err)
	}
	if state := readingParam(rows[0], "input_state"); state == "absent" {
		t.Fatalf("input_state is absent though the facts are stored, item %+v", w.item(cwKey(cwBand, "S1")))
	}
}

// faFailingUpdate fails the first write that makes a waiting item due.
type faFailingUpdate struct {
	*wlItems
	failed atomic.Bool
}

func (s *faFailingUpdate) Update(ctx context.Context, items []workitem.Item) error {
	for _, it := range items {
		if it.State == workitem.StatePending && !it.NextTryAt.Equal(waitingAt) && s.failed.CompareAndSwap(false, true) {
			return errors.New("the database is gone")
		}
	}
	return s.wlItems.Update(ctx, items)
}

func TestParkedOnUnplannedFactsReleasedOnceAfterAFailedWrite(t *testing.T) {
	t.Parallel()
	// covers: A2
	w, items := faParkedWorld(t)
	failing := &faFailingUpdate{wlItems: w.items}
	w.real = failing

	w.boot(t)
	w.clk.Advance(workEvery)
	w.turn(t)

	if !failing.failed.Load() {
		t.Fatal("no write failed")
	}
	for _, it := range items {
		faAbsent(t, w, it)
	}
}
