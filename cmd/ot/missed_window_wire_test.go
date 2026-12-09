package main

import (
	"context"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/datacheck"
	"github.com/andrewrong/optdesk/internal/notify"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/coverage"
	"github.com/andrewrong/optdesk/internal/store/finding"
)

// quietProbe answers every question of the data_check rules with nothing.
type quietProbe struct{}

func (quietProbe) RepeatedReadings(context.Context, []string, contracts.Day, contracts.Day) ([]finding.ReadingRepeat, error) {
	return nil, nil
}
func (quietProbe) LateOpenQuotes(context.Context, contracts.Day, contracts.Day) ([]finding.LateQuotes, error) {
	return nil, nil
}
func (quietProbe) NewestCandidateRuns(context.Context, contracts.Day, contracts.Day) ([]finding.CandidateRun, error) {
	return nil, nil
}
func (quietProbe) SettingsChangedAt(context.Context) (time.Time, bool, error) {
	return time.Time{}, false, nil
}
func (quietProbe) OpenGaps(context.Context) ([]finding.OpenGap, error) { return nil, nil }
func (quietProbe) EarningsChecks(context.Context, contracts.Day, contracts.Day) ([]finding.EarningsCheck, error) {
	return nil, nil
}
func (quietProbe) BarShapes(context.Context, contracts.Day, contracts.Day) ([]finding.BarShape, error) {
	return nil, nil
}
func (quietProbe) VolDivergences(context.Context, contracts.Day, contracts.Day) ([]finding.VolDivergence, error) {
	return nil, nil
}
func (quietProbe) Close() error { return nil }

// storedRun records the run data_check writes.
type storedRun struct {
	finding.Writer
	got *finding.Run
}

func (w storedRun) InsertRun(_ context.Context, r finding.Run) (finding.Run, error) {
	*w.got = r
	r.RunID = 1
	return r, nil
}
func (w storedRun) MarkNoticed(context.Context, int64) error { return nil }
func (w storedRun) Close() error                             { return nil }

// ledgerCov reads the coverage cell of one dataset and day from the ledger the way rd.coverage_day_r1 does for the
// two states this test needs: a no_value key whose newest run has the reason missed_window is a missed key.
type ledgerCov struct {
	coverage.Reader
	led     *opsMem
	day     contracts.Day
	dataset string
	keys    []contracts.ExpectedKey
}

func (c ledgerCov) Cells(ctx context.Context, _, _ contracts.Day) ([]coverage.Cell, error) {
	present, _ := c.led.Present(ctx, c.day)
	cell := coverage.Cell{Day: c.day, Dataset: c.dataset, Keys: len(c.keys)}
	for _, k := range c.keys {
		if present[k] != store.StatusNoValue {
			cell.Missing++
			continue
		}
		cell.NoValue++
		runs := c.led.runsOf(c.day, k)
		if len(runs) > 0 && runs[len(runs)-1].ReasonCode == "missed_window" {
			cell.MissedKeys = append(cell.MissedKeys, k.SubjectKey)
		}
	}
	return []coverage.Cell{cell}, nil
}

func (ledgerCov) Sessions(_ context.Context, cal string, _, to contracts.Day) ([]coverage.Session, error) {
	return []coverage.Session{{Calendar: cal, Day: "2026-11-25", IsSession: true}}, nil
}

func (ledgerCov) Close() error { return nil }

type deadBroker struct{ broker.Broker }

// covers: A5
func TestMissedWindowReachesDataCheck(t *testing.T) {
	t.Parallel()
	const day = contracts.Day("2026-11-25")
	// 15:00 in New York: the 09:45 slot of the day is over.
	now := time.Date(2026, 11, 25, 20, 0, 0, 0, time.UTC)
	d := newDeps()
	f := jobFactory{d: d, clk: fakeClock{now}, snap: struct{ store.QuoteSnapshotStore }{}, inst: struct{ store.InstrumentStore }{}}
	job, err := f.quoteSnapshot(deadBroker{})
	if err != nil {
		t.Fatal(err)
	}

	led := newOpsMem(day)
	key := contracts.ExpectedKey{DatasetID: "obs.quote_snapshot", SubjectKey: "0945"}
	clk := clockwork.NewFakeClockAt(now)
	if _, err := d.newKeyRunner(led, nil, clk).RunKey(t.Context(), job, day, key, 1, time.Time{}, now.Add(time.Hour), ""); err != nil {
		t.Fatal(err)
	}
	if runs := led.runsOf(day, key); len(runs) != 1 || runs[0].ReasonCode != "missed_window" {
		t.Fatalf("runs %+v, want one with reason missed_window", runs)
	}

	var stored finding.Run
	o := dataCheckOpeners{
		writer: func(context.Context, string) (finding.Writer, error) { return storedRun{got: &stored}, nil },
		probe:  func(context.Context, string) (finding.Probe, error) { return quietProbe{}, nil },
		cov: func(context.Context, string) (coverage.Reader, error) {
			return ledgerCov{led: led, day: day, dataset: key.DatasetID, keys: []contracts.ExpectedKey{key}}, nil
		},
		sender: func() (notify.Sender, error) { return nil, nil },
		mk:     datacheck.New,
	}
	jc := &jobCtx{cfg: runOnceConfig{dataCheckDSN: "dc"}, extra: &closerSet{}}
	dc, err := (jobFactory{d: d, clk: fakeClock{now.Add(24 * time.Hour)}}).dataCheck(t.Context(), jc, o)
	if err != nil {
		t.Fatal(err)
	}
	if res := dc.Run(t.Context(), "2026-11-26", nil); res.Err != nil {
		t.Fatal(res.Err)
	}
	for _, f := range stored.Findings {
		if f.Rule == finding.RuleCaptureGap && f.Dataset == key.DatasetID && f.Day == day && f.Subject == "0945" &&
			len(f.Evidence) == 1 && f.Evidence[0].Name == "missed_window" {
			return
		}
	}
	t.Fatalf("data_check did not report the missed 0945 slot: %+v", stored.Findings)
}
