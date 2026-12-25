package main

import (
	"reflect"
	"slices"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/valueimportapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
	"github.com/andrewrong/optdesk/internal/store/observationmem"
)

// Two stocks, one complete and one lacking the last days: the request of the gap names the second only.
func TestFillPassNamesMissingSubjects(t *testing.T) {
	// covers: A4
	t.Parallel()
	other := fwSubject(fwConID + 1)
	w := newFW(t, false, fwKey, other)
	w.store.seed(fwConID, "ibkr", fwDays("2026-12-01", fwDue)...)
	w.store.seed(fwConID+1, "ibkr", fwDays("2026-12-01", "2026-12-22")...)

	w.turn(t, 1)

	reqs := w.queue.requests()
	if len(reqs) != 1 || reqs[0].Day != string(fwDue) || !slices.Equal(reqs[0].Subjects, []string{other}) {
		t.Fatalf("requests %+v, want one of %s naming %s", reqs, fwDue, other)
	}
}

// Every automatic request that is forced names what it re-runs.
func TestAutomaticRequestsNeverForceWholeDay(t *testing.T) {
	// covers: A5
	t.Parallel()
	t.Run("fill pass over keys marked present", func(t *testing.T) {
		t.Parallel()
		const lost = contracts.Day("2026-10-16")
		w := newFW(t, false, fwKey)
		ledger := w.realPresence(t, barsDataset, fwKey)
		w.store.seed(fwConID, "ibkr", append(fwDays("2026-09-01", "2026-10-09"), fwDays("2026-10-19", fwDue)...)...)
		w.setDone(barsDataset, fwKey, "2026-09-01", fwDue)
		w.collected(t, ledger, lost)
		if err := w.host.auditFill(t.Context(), w.host.fillPassOf(), barsDataset); err != nil {
			t.Fatal(err)
		}
		w.turn(t, 1)
		reqs := w.queue.requests()
		if len(reqs) != 1 || !reqs[0].Force || !slices.Equal(reqs[0].Subjects, []string{fwKey}) {
			t.Fatalf("requests %+v, want one forced naming %s", reqs, fwKey)
		}
	})
	t.Run("reopen-gaps", func(t *testing.T) {
		t.Parallel()
		cs, err := fredContracts()
		if err != nil {
			t.Fatal(err)
		}
		asOf := completeness.ObservationDay("2026-12-02")
		// DFF and DGS2 lack their newest day; DGS2 lacks an older one too, which the same run fetches.
		lacks := map[string][]string{"DFF": {"2026-11-27"}, "DGS2": {"2026-11-20", "2026-11-30"}}
		byID := map[string][]contracts.SeriesPoint{}
		for _, c := range cs {
			for _, k := range completeness.ExpectedKeys(c, asOf) {
				if !slices.Contains(lacks[k.Subject], string(k.Day)) {
					byID[k.Subject] = append(byID[k.Subject], point(k.Subject, string(k.Day), "present", 1.5))
				}
			}
		}
		obs := observationmem.NewMemory(nil)
		if _, err := seedRaw(t.Context(), seriesFake{byID}, obs, cs, asOf, fwNow); err != nil {
			t.Fatal(err)
		}
		reqs, err := gapRequests(t.Context(), obs, cs, asOf)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string][]string{}
		for _, r := range reqs {
			got[r.Day] = r.Subjects
		}
		want := map[string][]string{"2026-11-27": {"DFF"}, "2026-11-30": {"DGS2"}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("requests %+v, want subjects %v", reqs, want)
		}
	})
	t.Run("gate run after a valuation import", func(t *testing.T) {
		t.Parallel()
		h, fp := newRefreshFixture(t, finishedRuns("AAA Inc"), []valueimportapi.RowPlan{insRow("US:AAA", "AAA")})
		confirmDoc(t, h, "confirm")
		if len(fp.enqueued) != 1 || !fp.enqueued[0].Force || !slices.Equal(fp.enqueued[0].Subjects, []string{"AAA Inc"}) {
			t.Fatalf("enqueued %+v, want one forced naming AAA Inc", fp.enqueued)
		}
	})
}

// The catch-up pass names what each request lacks, from the store's gaps or from the ledger's open keys.
func TestCatchUpNamesMissingSubjects(t *testing.T) {
	// covers: A4
	t.Parallel()
	t.Run("contract gaps", func(t *testing.T) {
		t.Parallel()
		r := newCGRig(t, postNow, barsContract("2026-11-02", "AAPL", "MSFT"))
		r.valid(t, "obs.price_bar", "AAPL", cgDays("2026-11-02", "2026-11-05")...)
		r.valid(t, "obs.price_bar", "MSFT", "2026-11-02", "2026-11-03", "2026-11-05")
		got := r.pass(t)
		if len(got) != 1 || got[0].Day != "2026-11-04" || !slices.Equal(got[0].Subjects, []string{"MSFT"}) {
			t.Fatalf("requests %+v, want 11-04 naming MSFT", got)
		}
	})
	t.Run("open keys of the ledger", func(t *testing.T) {
		t.Parallel()
		stored, confirmed, lacking := cuKey("AAPL"), cuKey("CONFIRMED"), cuKey("MSFT")
		keys := []contracts.ExpectedKey{stored, confirmed, lacking}
		led := newOpsMem("")
		markAll(t, led, store.StatusPresent, stored)
		markAll(t, led, store.StatusNoValue, confirmed)
		recordRuns(t, led, store.Run{Status: store.RunDone}, confirmed)
		r := cuOwnerRig(t, led, keys, cuJob{id: "compute_figures", keys: keys})
		r.host.catchUpPass(t.Context())
		n := 0
		for _, e := range r.post.enqueued {
			if e.JobID != "compute_figures" {
				continue
			}
			n++
			if !slices.Equal(e.Subjects, []string{"MSFT"}) {
				t.Fatalf("request %+v, want it to name MSFT only", e)
			}
		}
		if n == 0 {
			t.Fatal("no request of compute_figures")
		}
	})
}

// The console runs a request with the subjects it names.
func TestConsoleRunPassesNamedSubjects(t *testing.T) {
	// covers: A1
	t.Parallel()
	w := newFW(t, false, fwKey)
	named := []string{fwKey}
	if _, err := w.queue.Enqueue(t.Context(), jobrequest.Request{JobID: "bars_refresh", Day: string(fwDue), Subjects: named}); err != nil {
		t.Fatal(err)
	}
	w.turn(t, 1)
	if len(w.opts) == 0 || !slices.Equal(w.opts[0].Subjects, named) {
		t.Fatalf("options %+v, want subjects %v", w.opts, named)
	}
}
