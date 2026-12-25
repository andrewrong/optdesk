package computefigures

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/own"
	"github.com/andrewrong/optdesk/internal/compute/rules"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// countFigs counts the calls of the compute methods, by the figure asked for and the day.
type countFigs struct {
	compute.Figures
	calls map[string]int
}

func counting(f compute.Figures) *countFigs { return &countFigs{Figures: f, calls: map[string]int{}} }

func (c *countFigs) note(id string, d contracts.Day) { c.calls[id+"@"+string(d)]++ }

func (c *countFigs) total() int {
	n := 0
	for _, v := range c.calls {
		n += v
	}
	return n
}

func (c *countFigs) HistoricalVol(id string, s compute.Series, d contracts.Day) compute.Figure {
	c.note(id, d)
	return c.Figures.HistoricalVol(id, s, d)
}

func (c *countFigs) Combine(id string, p []compute.Figure, d contracts.Day) compute.Figure {
	c.note(id, d)
	return c.Figures.Combine(id, p, d)
}

func (c *countFigs) IvRank(id string, s compute.Series, d contracts.Day) compute.Figure {
	c.note(id, d)
	return c.Figures.IvRank(id, s, d)
}

func (c *countFigs) IvPercentile(id string, s compute.Series, d contracts.Day) compute.Figure {
	c.note(id, d)
	return c.Figures.IvPercentile(id, s, d)
}

func (c *countFigs) Ratio(id string, a, b compute.Series, d contracts.Day) compute.Figure {
	c.note(id, d)
	return c.Figures.Ratio(id, a, b, d)
}

func (c *countFigs) PercentileInYears(id string, s compute.Series, d contracts.Day) compute.Figure {
	c.note(id, d)
	return c.Figures.PercentileInYears(id, s, d)
}

func (c *countFigs) MovingAverageGap(id string, s compute.Series, d contracts.Day) compute.Figure {
	c.note(id, d)
	return c.Figures.MovingAverageGap(id, s, d)
}

// gateWorld is world() with bars of SPY and the indices' series, so every step of the job has something to do.
func gateWorld() (*fx, *fakeBars) {
	f := world()
	f.addPoint("VIXCLS", dayD, 20)
	f.addPoint("VXVCLS", dayD, 22)
	addIvRv20Inputs(f)
	b := &fakeBars{}
	b.addCloses(basisTrades, dayD, alternating(150))
	return f, b
}

func TestUnchangedInputsSkipCompute(t *testing.T) {
	// covers: A1
	t.Parallel()
	f, b := gateWorld()
	figs := counting(realFigs())
	j := hvJob(t, f, b, figs)
	runAll(t, j)
	if figs.total() == 0 || f.inserts == 0 {
		t.Fatalf("first run computed %d times and wrote %d readings", figs.total(), f.inserts)
	}
	clear(figs.calls)
	wrote := f.inserts
	runAll(t, j)
	if figs.total() != 0 || f.inserts != wrote {
		t.Fatalf("second run: compute calls %v, %d new readings; want none", figs.calls, f.inserts-wrote)
	}
}

// editedRules is the rules table with one rule changed.
type editedRules struct {
	compute.Rules
	id   string
	edit func(*compute.Rule)
}

func (e editedRules) Rule(id string) (compute.Rule, bool) {
	r, ok := e.Rules.Rule(id)
	if ok && id == e.id {
		e.edit(&r)
	}
	return r, ok
}

func gateJob(t *testing.T, f *fx, b *fakeBars, figs compute.Figures, rs compute.Rules) contracts.Job {
	t.Helper()
	st := f.stores()
	st.IndexIDs = newIndexes()
	st.PriceBars = b
	j, err := New(st, figs, rs, own.NewUnits(), own.NewSeriesOps(), clockwork.NewFakeClockAt(closeD.Add(20*time.Minute)))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return j
}

func TestFormulaOrRuleChangeRecomputes(t *testing.T) {
	// covers: A2
	t.Parallel()
	const id = "market.vix_term_ratio"
	for name, edit := range map[string]func(*compute.Rule){
		"formula version": func(r *compute.Rule) { r.Version++ },
		"rule parameter":  func(r *compute.Rule) { r.MaxAgeDays++ },
		"rule hash":       func(r *compute.Rule) { r.Hash = "other" },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, b := gateWorld()
			runAll(t, gateJob(t, f, b, realFigs(), rules.New()))
			before := reading(t, f, id, kindMarket, "VIXCLS")
			figs := counting(realFigs())
			runAll(t, gateJob(t, f, b, figs, editedRules{Rules: rules.New(), id: id, edit: edit}))
			// The fixture's ok rv20 rows of the indices have no bars: a new job computes their (discarded) missing
			// answer once more, which is not what this test is about.
			delete(figs.calls, "market.rv20@"+string(dayD))
			after, _ := f.LatestReadings(context.Background(), id, kindMarket, "VIXCLS", dayD, dayD)
			if figs.total() != 1 || figs.calls[id+"@"+string(dayD)] != 1 {
				t.Fatalf("compute calls %v, want only %s", figs.calls, id)
			}
			if len(after) != 1 || after[0].Rev != before.Rev+1 || after[0].RowsSha256 == before.RowsSha256 {
				t.Fatalf("stored %+v after %+v, want a new rev with a new hash", after, before)
			}
		})
	}
}

// secondStock adds QQQ (id 2) with the same option rows day and its own closes.
func secondStock(f *fx, b *fakeBars) {
	f.latest = append(f.latest, store.OptionEodLatest{UnderlyingID: 2, SessionDay: dayD})
	f.names[2] = "QQQ"
	row := eodRow(200, new(float64(9)), new(float64(11)), new(0.3), closeD)
	row.UnderlyingID = 2
	f.eod[2] = []contracts.OptionEod{row}
	for _, r := range b.rows["1|trades"] {
		r.InstrumentID = 2
		b.rows["2|trades"] = append(b.rows["2|trades"], r)
	}
}

func TestBarChangeDirtiesOnlyItsSubjectWindow(t *testing.T) {
	// covers: A3
	t.Parallel()
	for name, tc := range map[string]struct {
		age  int // calendar days (and closes) before dayD of the changed bar
		want []string
	}{
		"inside every window":     {age: 3, want: []string{"rv20", "rv60", "rv120", "vol_forecast", "vol_edge", "vol_forecast_err", "hv30_own"}},
		"beyond 20 and 30 closes": {age: 45, want: []string{"rv60", "rv120", "vol_forecast", "vol_edge", "vol_forecast_err"}},
		"only the forecast error": {age: 135, want: []string{"vol_forecast_err"}},
		"beyond every window":     {age: 145, want: nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, b := gateWorld()
			secondStock(f, b)
			j := gateJob(t, f, b, realFigs(), rules.New())
			runAll(t, j)
			hashes := func() map[string]string {
				out := map[string]string{}
				for _, r := range f.readings {
					out[r.Name+"|"+r.Subject] = r.RowsSha256
				}
				return out
			}
			before := hashes()
			rows := b.rows["1|trades"]
			rows[len(rows)-1-tc.age].Close = "103"
			runAll(t, j)
			var changed []string
			for k, h := range hashes() {
				if before[k] != h {
					changed = append(changed, k)
				}
			}
			var want []string
			for _, n := range tc.want {
				want = append(want, "market."+n+"|SPY")
			}
			slices.Sort(changed)
			slices.Sort(want)
			if !slices.Equal(changed, want) {
				t.Fatalf("recomputed %v, want %v", changed, want)
			}
		})
	}
}

func jobOf(t *testing.T, st ComputeStores, figs compute.Figures) contracts.Job {
	t.Helper()
	j, err := New(st, figs, rules.New(), own.NewUnits(), own.NewSeriesOps(), clockwork.NewFakeClockAt(closeD.Add(20*time.Minute)))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return j
}
