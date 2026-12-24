package main

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/coverage"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
	"github.com/andrewrong/optdesk/internal/store/observationmem"
)

func TestFillPassTwoMonthHoleOneRequest(t *testing.T) {
	t.Parallel()
	// covers: A1
	for name, yfinance := range map[string]bool{"ib history": false, "yfinance history": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newFW(t, yfinance, fwKey)
			source := "ibkr"
			if yfinance {
				source = "yfinance"
			}
			w.store.seed(fwConID, source, fwDays("2026-09-01", "2026-09-30")...)
			w.store.seed(fwConID, source, fwDays("2026-12-01", fwDue)...)

			w.turn(t, 1)
			if got, want := w.requests(), []string{"bars_refresh 2026-11-30"}; !slices.Equal(got, want) {
				t.Fatalf("requests %v, want %v", got, want)
			}
			w.turn(t, 1)

			if got, want := w.store.barDays(fwConID), fwDays("2026-09-01", fwDue); !slices.Equal(got, want) {
				t.Fatalf("%d bar days, want %d", len(got), len(want))
			}
			p := w.progress.of(barsDataset, fwKey)
			if p.StartDay != "2026-09-01" || p.DoneThrough != fwDue || p.GapFrom != "" {
				t.Fatalf("progress %+v", p)
			}
			w.turn(t, 1)
			if got := w.requests(); len(got) != 1 {
				t.Fatalf("requests %v, want one", got)
			}
		})
	}
}

// reads is how often the pass read the progress or the stored rows.
func (w *fwWorld) reads() int { return w.progress.lists + len(w.store.views) }

func TestFillPassIdleReadsNothing(t *testing.T) {
	t.Parallel()
	// covers: A2
	w := newFW(t, false, fwKey)
	w.store.seed(fwConID, "ibkr", fwDays("2026-12-01", fwDue)...)
	w.turn(t, 1)
	if p := w.progress.of(barsDataset, fwKey); p.DoneThrough != fwDue {
		t.Fatalf("progress %+v", p)
	}
	reads := w.reads()

	// 12-24 closes at 21:00 UTC: its day is due at 00:00 UTC of 12-25.
	w.clk.Advance(12*time.Hour - time.Second)
	w.turn(t, 3)
	if w.reads() != reads || len(w.requests()) != 0 {
		t.Fatalf("idle pass read %d times and requested %v", w.reads()-reads, w.requests())
	}
	w.clk.Advance(time.Second)
	w.turn(t, 1)
	if got, want := w.requests(), []string{"bars_refresh 2026-12-24"}; !slices.Equal(got, want) {
		t.Fatalf("requests after the close %v, want %v", got, want)
	}
}

// A failed request is asked again when its backoff ends, not only at the next close.
func TestFillPassRetriesAtNextTry(t *testing.T) {
	t.Parallel()
	w := newFW(t, false, fwKey)
	w.store.seed(fwConID, "ibkr", fwDays("2026-12-01", "2026-12-22")...)
	w.source.fail = refusedErr{} // permanent, so the job does not pause and retry by itself
	w.turn(t, 2)
	p := w.progress.of(barsDataset, fwKey)
	if p.FailCount != 1 || !p.NextTryAt.Equal(fwNow.Add(time.Hour)) || p.DoneThrough != contracts.Day("2026-12-22") {
		t.Fatalf("progress %+v", p)
	}
	w.source.fail = nil
	w.clk.Advance(time.Hour - time.Second)
	w.turn(t, 1)
	if got := w.requests(); len(got) != 1 {
		t.Fatalf("requests in the backoff %v", got)
	}
	w.clk.Advance(time.Second)
	w.turn(t, 2)
	if got := w.requests(); len(got) != 2 {
		t.Fatalf("requests after the backoff %v", got)
	}
	if p := w.progress.of(barsDataset, fwKey); p.DoneThrough != fwDue || p.FailCount != 0 {
		t.Fatalf("progress %+v", p)
	}
}

type refusedErr struct{}

func (refusedErr) Error() string             { return "refused" }
func (refusedErr) Kind() contracts.ErrorKind { return contracts.Permanent }

func TestFillPassNewSubject(t *testing.T) {
	t.Parallel()
	// covers: A3
	w := newFW(t, false, fwKey)
	w.turn(t, 1)
	if got, want := w.requests(), []string{"bars_refresh 2026-12-23"}; !slices.Equal(got, want) {
		t.Fatalf("requests %v, want %v", got, want)
	}
	w.turn(t, 1) // the job pulls its whole first window
	got := w.store.barDays(fwConID)
	if len(got) < 250 || got[len(got)-1] != fwDue {
		t.Fatalf("%d bar days after the first pull", len(got))
	}
	p := w.progress.of(barsDataset, fwKey)
	if p.StartDay != got[0] || p.DoneThrough != fwDue {
		t.Fatalf("progress %+v, first bar %s", p, got[0])
	}

	// The next close: only the day after the progress is looked at, though an older day was lost.
	delete(w.store.bars[fwConID], "trades|"+string(got[10]))
	w.clk.Advance(36 * time.Hour) // 12-26 00:00 UTC: 12-24 and 12-25 are due
	w.turn(t, 1)
	if got, want := w.requests()[1:], []string{"bars_refresh 2026-12-25"}; !slices.Equal(got, want) {
		t.Fatalf("later requests %v, want %v", got, want)
	}
}

func TestFillPassRestartContinues(t *testing.T) {
	t.Parallel()
	// covers: A4
	w := newFW(t, false, fwKey)
	// The days before the progress are not stored: looking at them again would request them.
	w.store.seed(fwConID, "ibkr", fwDays("2026-12-21", fwDue)...)
	w.setDone(barsDataset, fwKey, "2026-09-01", "2026-12-18")
	w.restart(t)
	w.turn(t, 1)

	if len(w.requests()) != 0 {
		t.Fatalf("requests %v", w.requests())
	}
	for _, from := range w.store.froms {
		if from < "2026-12-19" {
			t.Fatalf("the pass read from %s, before the progress", from)
		}
	}
	if p := w.progress.of(barsDataset, fwKey); p.DoneThrough != fwDue || p.StartDay != "2026-09-01" {
		t.Fatalf("progress %+v", p)
	}
}

func TestFillPassWeeklyAuditRefillsLostRange(t *testing.T) {
	t.Parallel()
	// covers: A5
	w := newFW(t, false, fwKey)
	w.store.seed(fwConID, "ibkr", fwDays("2026-09-01", fwDue)...)
	w.turn(t, 1)
	if p := w.progress.of(barsDataset, fwKey); p.DoneThrough != fwDue || len(w.requests()) != 0 {
		t.Fatalf("progress %+v, requests %v", p, w.requests())
	}
	for _, d := range fwDays("2026-10-05", "2026-10-16") {
		delete(w.store.bars[fwConID], "trades|"+string(d))
	}
	led := &fwScanLedger{}
	cs, ids, err := catchUpContractCalendars(t.Context(), w.host.log, fwCalendar{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	w.host.setContractPass(contractPass{contracts: cs, calendars: ids, obs: w.store, sessions: fwCalendar{},
		scanLedger: led, scanWeekday: fwNow.Weekday()})
	// Only the dataset of the world's fill pass is in this test.
	w.host.cp.contracts = slices.DeleteFunc(w.host.cp.contracts, func(c completeness.Contract) bool { return c.Dataset != barsDataset })

	if err := w.host.weeklyScan(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(w.requests()) != 0 || led.at.IsZero() {
		t.Fatalf("the weekly scan requested %v, finished at %v", w.requests(), led.at)
	}
	w.turn(t, 1)
	if got, want := w.requests(), []string{"bars_refresh 2026-10-16"}; !slices.Equal(got, want) {
		t.Fatalf("requests %v, want %v", got, want)
	}
	if asked := w.host.fill.pending[1].asked[fwKey]; len(asked) != 1 || asked[0].From != "2026-10-05" || asked[0].To != "2026-10-16" {
		t.Fatalf("asked %v", asked)
	}
	w.turn(t, 1)
	if got, want := w.store.barDays(fwConID), fwDays("2026-09-01", fwDue); !slices.Equal(got, want) {
		t.Fatalf("%d bar days, want %d", len(got), len(want))
	}
	if p := w.progress.of(barsDataset, fwKey); p.DoneThrough != fwDue {
		t.Fatalf("progress %+v", p)
	}
}

// fwScanLedger keeps the time of the last weekly scan.
type fwScanLedger struct{ at time.Time }

func (l *fwScanLedger) LastScan(context.Context) (time.Time, error) { return l.at, nil }
func (l *fwScanLedger) SetLastScan(_ context.Context, at time.Time) error {
	l.at = at
	return nil
}

func TestCatchUpSkipsFillPassDatasets(t *testing.T) {
	t.Parallel()
	// covers: A6
	for name, on := range map[string]bool{"fill pass on": true, "fill pass off": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newFW(t, false, fwKey, "USDJPY")
			if !on {
				w.host.setFillPass(nil)
			}
			cs, ids, err := catchUpContractCalendars(t.Context(), w.host.log, fwCalendar{}, nil)
			if err != nil {
				t.Fatal(err)
			}
			w.host.setContractPass(contractPass{contracts: cs, calendars: ids, obs: observationmem.NewMemory(nil), sessions: fwCalendar{}})
			w.host.cov = cuCoverage{days: cuDays, gap: map[string]coverage.State{"obs.fundamental_fact": coverage.StateMissing}}

			w.host.catchUpPass(t.Context())

			jobsAsked := map[string]bool{}
			for _, r := range w.queue.requests() {
				jobsAsked[r.JobID] = true
			}
			for _, job := range []string{"bars_refresh", "fx_refresh"} {
				if jobsAsked[job] == on {
					t.Errorf("%s asked = %v with the fill pass on = %v: %v", job, jobsAsked[job], on, w.requests())
				}
			}
			// the other datasets keep the old pass
			if !jobsAsked["fundamentals"] {
				t.Errorf("fundamentals not asked: %v", w.requests())
			}
		})
	}
}

// A key the job never ran is no empty answer of the source: counted as one, its hole would be skipped for good.
func TestFillPassKeyNotRunIsNotAnswered(t *testing.T) {
	t.Parallel()
	ran, held := fwKey, fwSubject(fwConID+1)
	w := newFW(t, false, ran, held)
	for _, id := range []int64{fwConID, fwConID + 1} {
		w.store.seed(id, "ibkr", fwDays("2026-12-01", "2026-12-17")...)
		w.store.seed(id, "ibkr", fwDays("2026-12-21", fwDue)...)
	}
	w.held = map[string]bool{held: true}
	w.turn(t, 2) // one request of both, run for one

	if p := w.progress.of(barsDataset, ran); p.DoneThrough != fwDue {
		t.Fatalf("progress of the run key %+v", p)
	}
	if p := w.progress.of(barsDataset, held); p.EmptyTries != 0 || !p.LastTryAt.IsZero() || p.GapFrom != "2026-12-18" {
		t.Fatalf("progress of the held key %+v", p)
	}
	w.held = nil
	w.clk.Advance(12 * time.Hour)
	w.turn(t, 3)
	if got := w.store.barDays(fwConID + 1); !slices.Contains(got, "2026-12-18") {
		t.Fatalf("the hole was not asked again: %v", w.requests())
	}
}

// An exchange rate hole longer than the job's lookback is cut into pieces the job can reach over.
func TestFillPassLongFxHole(t *testing.T) {
	t.Parallel()
	w := newFW(t, false, "USDJPY")
	w.store.seedRates(fwDays("2026-09-01", "2026-09-30")...)
	w.store.seedRates(fwDays("2026-12-01", fwDue)...)
	w.turn(t, 1)
	n := len(w.requests())
	if n < 3 || n > 6 {
		t.Fatalf("requests %v", w.requests())
	}
	w.turn(t, n)
	for _, d := range fwDays("2026-09-01", fwDue) {
		if _, ok := w.store.rates[d]; !ok {
			t.Fatalf("rate of %s still missing after %v", d, w.requests())
		}
	}
	if p := w.progress.of(fxDataset, "USDJPY"); p.DoneThrough != fwDue || p.GapFrom != "" {
		t.Fatalf("progress %+v", p)
	}
}

func TestFillPassCapsRequests(t *testing.T) {
	t.Parallel()
	w := newFW(t, false, fwKey)
	// Every other session of four months is stored: far more holes than one pass may request.
	days := fwDays("2026-08-03", fwDue)
	for i := 0; i < len(days); i += 2 {
		w.store.seed(fwConID, "ibkr", days[i])
	}
	w.store.seed(fwConID, "ibkr", fwDue)
	w.turn(t, 1)
	if n := len(w.requests()); n != 40 {
		t.Fatalf("%d requests in the first pass, want 40", n)
	}
	w.turn(t, 40)
	w.clk.Advance(30 * time.Minute)
	w.turn(t, 1)
	if n := len(w.requests()); n <= 40 {
		t.Fatalf("the rest was not requested: %d", n)
	}
}

// A request the owner withdrew is not waited for: its range is asked again at the next close.
func TestFillPassAsksAWithdrawnRangeAgain(t *testing.T) {
	t.Parallel()
	w := newFW(t, false, fwKey)
	w.store.seed(fwConID, "ibkr", fwDays("2026-12-01", "2026-12-17")...)
	w.store.seed(fwConID, "ibkr", fwDays("2026-12-21", fwDue)...)
	w.turn(t, 1)
	w.queue.update(1, func(r *jobrequest.Row) { r.WithdrawnAt = w.clk.Now() })
	w.turn(t, 1)
	w.clk.Advance(12 * time.Hour)
	w.turn(t, 1)
	if got, want := w.requests(), []string{"bars_refresh 2026-12-18", "bars_refresh 2026-12-18"}; !slices.Equal(got[:min(len(got), 2)], want) {
		t.Fatalf("requests %v, want the hole twice", got)
	}
}
