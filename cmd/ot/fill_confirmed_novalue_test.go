package main

import (
	"encoding/csv"
	"log/slog"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// sampleNoValue is the newest row of the subject's code in the captured requests of iv_history_jp
// (testdata/iv_history_jp_no_value.txt): a key already marked no_value that was asked again and again.
func sampleNoValue(t *testing.T, code string) (subject string, day contracts.Day) {
	t.Helper()
	f, err := os.Open("testdata/iv_history_jp_no_value.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	r := csv.NewReader(f)
	r.Comma = '\t'
	rows, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows[1:] {
		if row[6] != "market.iv_ibkr|underlying|"+code || row[7] != string(store.StatusNoValue) {
			continue
		}
		subject, day = row[6], contracts.Day(row[2])
	}
	if subject == "" {
		t.Fatalf("no sample row of %s", code)
	}
	return subject, day
}

// The fill pass leaves a day the ledger confirmed without value alone and goes past it; a subject that lacks the
// same day is still named, and so is one whose no_value run did not end normally.
func TestFillPassNamesMissingSubjectsNotConfirmedNoValue(t *testing.T) {
	// covers: A4
	t.Parallel()
	subject, day := sampleNoValue(t, "6981")
	lacking, _ := sampleNoValue(t, "9501")
	key := func(s string) contracts.ExpectedKey {
		return contracts.ExpectedKey{DatasetID: readingsDataset, SubjectKey: s}
	}
	for _, tc := range []struct {
		name string
		run  store.Run
		want []string
	}{
		{"confirmed", store.Run{Status: store.RunDone}, []string{lacking}},
		{"expired", store.Run{Status: store.RunDone, ReasonCode: "expired"}, []string{subject, lacking}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			led := swLedger{newOpsMem("")}
			if err := led.MarkPresent(t.Context(), day, key(subject), store.StatusNoValue); err != nil {
				t.Fatal(err)
			}
			run := tc.run
			run.ID, run.Day, run.Key = "r1", day, key(subject)
			if err := led.RecordRun(t.Context(), run); err != nil {
				t.Fatal(err)
			}
			at, err := time.Parse(time.DateOnly, string(addDays(day, 1)))
			if err != nil {
				t.Fatal(err)
			}
			clk := clockwork.NewFakeClockAt(at.Add(12 * time.Hour))
			queue, progress := &fwQueue{cgPoster{clk: clk}}, newFWProgress()
			host := newConsoleHost(queue, &jcLog{}, led, clk, slog.New(slog.DiscardHandler), queue, nil)
			host.set([]contracts.Job{cuJob{id: "iv_history_jp", keys: []contracts.ExpectedKey{key(subject), key(lacking)}}}, nil)
			sets := slices.DeleteFunc(ivFillSets(), func(s fillSet) bool { return s.job != "iv_history_jp" })
			host.setFillPass(newFillPass(progress, newFWStore(), fwCalendar{}, sets))

			host.fillTurn(t.Context())

			reqs := queue.requests()
			if len(reqs) != 1 || reqs[0].Day != string(day) || !slices.Equal(reqs[0].Subjects, tc.want) {
				t.Fatalf("requests %+v, want one of %s naming %v", reqs, day, tc.want)
			}
			if done := progress.of(readingsDataset, subject).DoneThrough; tc.name == "confirmed" && done != day {
				t.Fatalf("done through %q, want %s", done, day)
			}
			// The weekly audit does not take the confirmed day for a lost one.
			if err := host.auditFill(t.Context(), host.fillPassOf(), readingsDataset); err != nil {
				t.Fatal(err)
			}
			if done := progress.of(readingsDataset, subject).DoneThrough; tc.name == "confirmed" && done != day {
				t.Fatalf("done through %q after the audit, want %s", done, day)
			}
		})
	}
}
