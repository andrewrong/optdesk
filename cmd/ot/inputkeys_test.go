package main

import (
	"context"
	"slices"
	"testing"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/bar"
	"github.com/andrewrong/optdesk/internal/store/underlying"
)

type inputsOf interface {
	Inputs(key contracts.ExpectedKey) []contracts.ExpectedKey
}

type ikComputeCatalog struct{ store.OptionEodCatalog }
type ikEodReader struct{ store.OptionEodReader }
type ikTerms struct{ store.OptionTermsReader }
type ikNames struct{ store.InstrumentNameReader }
type ikSessions struct{ store.SessionDayReader }
type ikSeries struct{ store.SeriesReader }
type ikReadings struct{ store.ReadingStore }
type ikBars struct{ bar.BarStore }
type ikInstruments struct{ store.InstrumentStore }
type ikBroker struct{ broker.Broker }
type ikHistory struct{ broker.HistoryClient }

// inputRows is the stored list the inputs tests run over: a stock with an issuer, one without, a Japanese stock.
func inputRows() []underlying.Row {
	return listRowsOf(
		jobs.WatchEntry{Issuer: "cik:0000320193", Market: "US", Contract: broker.Contract{SecType: "STK", Symbol: "AAPL", ConID: 265598}},
		jobs.WatchEntry{Market: "US", Contract: broker.Contract{SecType: "STK", Symbol: "MSFT", ConID: 272093}},
	)
}

// assembleInputsWorld builds compute_figures and bars_refresh of every market as the wiring builds them, over the
// real constructors of both jobs, and returns the compute jobs by id and every key the bars jobs plan on day.
func assembleInputsWorld(t *testing.T) (compute map[string]contracts.Job, planned []contracts.ExpectedKey) {
	t.Helper()
	d := newDeps()
	base := jobFactory{d: d}.withList(inputRows()...)
	base.compute.Catalog, base.compute.OptionEod, base.compute.Terms = ikComputeCatalog{}, ikEodReader{}, ikTerms{}
	base.compute.Names, base.compute.SessionDays, base.compute.Series = ikNames{}, ikSessions{}, ikSeries{}
	base.compute.Readings, base.compute.PriceBars = ikReadings{}, ikBars{}
	base.inst, base.bars = ikInstruments{}, ikBars{}
	compute = map[string]contracts.Job{}
	for _, m := range marketsOf("compute_figures") {
		f := base
		f.market = m
		j, err := f.computeFigures()
		if err != nil {
			t.Fatalf("compute_figures %s: %v", m.ID, err)
		}
		compute[m.ID] = j
	}
	for _, m := range marketsOf("bars_refresh") {
		j, err := base.barsRefresh(ikBroker{}, ikHistory{}, m)
		if err != nil {
			t.Fatalf("bars_refresh %s: %v", m.ID, err)
		}
		keys, _, err := j.Plan(context.Background(), "2026-11-04")
		if err != nil {
			t.Fatalf("plan %s: %v", m.ID, err)
		}
		planned = append(planned, keys...)
	}
	return compute, planned
}

// hv30Inputs is what the assembled job id declares as inputs of the hv30 figure of subject; a job with no Inputs method
// fails the test.
func hv30Inputs(t *testing.T, id string, j contracts.Job, subject string) []contracts.ExpectedKey {
	t.Helper()
	in, ok := j.(inputsOf)
	if !ok {
		t.Fatalf("%s (%T) declares no inputs", id, j)
	}
	return in.Inputs(hv30Key(subject))
}

func hv30Key(subject string) contracts.ExpectedKey {
	return contracts.ExpectedKey{DatasetID: "readings.reading", SubjectKey: "market.hv30_own|underlying|" + subject}
}

// Subjects of the hv30 figure and the bars key bars_refresh plans for each.
var hv30Subjects = map[string]string{
	"XSP":  "index:XSP",
	"N225": "index:N225",
	"AAPL": "cik:0000320193",
	"MSFT": "sym:MSFT",
	"SPY":  "stock:SPY",
}

func TestDeclaredInputKeysMatchProducers(t *testing.T) {
	// covers: A3
	t.Parallel()
	compute, planned := assembleInputsWorld(t)
	for id, j := range compute {
		for subj := range hv30Subjects {
			got := hv30Inputs(t, id, j, subj)
			if len(got) == 0 {
				t.Errorf("%s %s: no input declared", id, subj)
			}
			for _, k := range got {
				if !slices.Contains(planned, k) {
					t.Errorf("%s %s: input %v is not planned by bars_refresh", id, subj, k)
				}
			}
		}
	}
}

func TestHv30WaitsForPriceBars(t *testing.T) {
	// covers: A4
	t.Parallel()
	compute, _ := assembleInputsWorld(t)
	for subj, barKey := range hv30Subjects {
		want := []contracts.ExpectedKey{{DatasetID: "obs.price_bar", SubjectKey: barKey}}
		found := false
		for id, j := range compute {
			if got := hv30Inputs(t, id, j, subj); slices.Equal(got, want) {
				found = true
			}
		}
		if !found {
			t.Errorf("hv30 of %s does not wait for %v", subj, want)
		}
	}
}

func TestHv30MissingBarDoesNotBlockOthers(t *testing.T) {
	// covers: A5
	t.Parallel()
	compute, _ := assembleInputsWorld(t)
	for id, j := range compute {
		for subj, barKey := range hv30Subjects {
			for other, otherKey := range hv30Subjects {
				if other == subj {
					continue
				}
				for _, k := range hv30Inputs(t, id, j, subj) {
					if k.SubjectKey == otherKey {
						t.Errorf("%s: hv30 of %s waits for the bar of %s (%s) as well as its own %s", id, subj, other, otherKey, barKey)
					}
				}
			}
		}
	}
}
