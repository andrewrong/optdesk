package datacheck

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/store/coverage"
	"github.com/andrewrong/optdesk/internal/store/finding"
)

var (
	usMarket = shared.Market{ID: "data_check", Calendar: "XNYS", Zone: "America/New_York", Offset: 120 * time.Minute,
		Calendars: []string{"XNYS", "XTKS"}, After: []string{"book_risk", "recon_bars"}, Rest: true}
	jpMarket = shared.Market{ID: "data_check_jp", Calendar: "XTKS", Zone: "Asia/Tokyo", Offset: 120 * time.Minute,
		Calendars: []string{"XNYS", "XTKS"}, After: []string{"book_risk_jp", "recon_bars_jp"}}
)

// cellCov is a coverage reader with the cells of a test.
type cellCov struct {
	fakeCov
	cells []coverage.Cell
}

func (c *cellCov) Cells(context.Context, contracts.Day, contracts.Day) ([]coverage.Cell, error) {
	return c.cells, nil
}

// quietProbe finds nothing in any table.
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

const union = "XNYS+XTKS"

func twoMarketCov() *cellCov {
	cov := &cellCov{}
	cov.days = map[string][]coverage.Session{
		"XNYS": sessions("2026-11-24", "2026-11-25"), "XTKS": sessions("2026-11-24", "2026-11-25"),
		union: sessions("2026-11-24", "2026-11-25"),
	}
	gap := func(ds string) coverage.Cell {
		return coverage.Cell{Dataset: ds, Day: "2026-11-25", Keys: 4, OK: 1, Missing: 3}
	}
	// A US dataset, a Tokyo dataset, an account-level one (US calendar), the exchange rate (both markets) and a
	// dataset no expected list names.
	cov.cells = []coverage.Cell{gap("obs.price_bar"), gap("jp.price_bar"), gap("account.position"), gap("obs.fx_rate"), gap("obs.other")}
	return cov
}

var twoMarketExpected = []ExpectedDataset{
	{"obs.price_bar", "XNYS"}, {"jp.price_bar", "XTKS"}, {"account.position", "XNYS"}, {"obs.fx_rate", union},
}

func runMarketCheck(t *testing.T, m shared.Market) (contracts.Job, *fakeOut, *fakeAnn) {
	t.Helper()
	out, ann := &fakeOut{markNew: true}, &fakeAnn{}
	j, err := New(Stores{Cov: twoMarketCov(), Probe: quietProbe{}, Out: out, Expected: twoMarketExpected, Announce: ann},
		clockwork.NewFakeClockAt(time.Date(2026, 11, 26, 23, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatal(err)
	}
	if j, err = WithMarket(j, m); err != nil {
		t.Fatal(err)
	}
	if res := j.Run(context.Background(), checkDay, nil); res.Err != nil {
		t.Fatalf("%s: %v", m.ID, res.Err)
	}
	return j, out, ann
}

func datasetsOf(out *fakeOut) []string {
	var ds []string
	for _, r := range out.inserted {
		for _, f := range r.Findings {
			ds = append(ds, f.Rule+"/"+f.Dataset+"/"+string(f.Day)+"/"+f.Subject)
		}
	}
	slices.Sort(ds)
	return ds
}

// covers: A3
func TestDataCheckPerMarketNoDuplicateFindings(t *testing.T) {
	t.Parallel()
	us, usOut, _ := runMarketCheck(t, usMarket)
	jp, jpOut, _ := runMarketCheck(t, jpMarket)
	if us.ID() != "data_check" || jp.ID() != "data_check_jp" {
		t.Errorf("ids %q %q", us.ID(), jp.ID())
	}
	usKeys, jpKeys := datasetsOf(usOut), datasetsOf(jpOut)
	for _, k := range usKeys {
		if slices.Contains(jpKeys, k) {
			t.Errorf("finding %s is stored by both instances", k)
		}
	}
	wantJP := []string{"capture_gap/jp.price_bar/2026-11-25/", "plan_absent/jp.price_bar/2026-11-24/XTKS"}
	if !slices.Equal(jpKeys, wantJP) {
		t.Errorf("the Tokyo instance stored %v, want %v", jpKeys, wantJP)
	}
	for _, ds := range []string{"obs.price_bar", "account.position", "obs.fx_rate", "obs.other"} {
		if !slices.Contains(usKeys, "capture_gap/"+ds+"/2026-11-25/") {
			t.Errorf("the US instance did not store the gap of %s: %v", ds, usKeys)
		}
	}
	if slices.Contains(usKeys, "capture_gap/jp.price_bar/2026-11-25/") {
		t.Errorf("the US instance stored the Tokyo dataset: %v", usKeys)
	}
}

// covers: A3
func TestDataCheckPerMarketAnnouncesOnce(t *testing.T) {
	t.Parallel()
	_, _, usAnn := runMarketCheck(t, usMarket)
	_, _, jpAnn := runMarketCheck(t, jpMarket)
	for _, m := range []struct {
		name string
		ann  *fakeAnn
		in   []string
		out  []string
	}{
		{"US", usAnn, []string{"account.position", "obs.fx_rate"}, []string{"jp.price_bar"}},
		{"Tokyo", jpAnn, []string{"jp.price_bar"}, []string{"account.position", "obs.fx_rate", "obs.price_bar"}},
	} {
		if len(m.ann.texts) != 1 {
			t.Fatalf("%s announced %d messages, want one", m.name, len(m.ann.texts))
		}
		for _, d := range m.in {
			if !strings.Contains(m.ann.texts[0], d) {
				t.Errorf("%s message lacks %s: %q", m.name, d, m.ann.texts[0])
			}
		}
		for _, d := range m.out {
			if strings.Contains(m.ann.texts[0], d) {
				t.Errorf("%s message names %s, a dataset of the other instance: %q", m.name, d, m.ann.texts[0])
			}
		}
	}
}

// covers: A3
func TestDataCheckInstanceScheduleAndAfter(t *testing.T) {
	t.Parallel()
	j, _, _ := runMarketCheck(t, jpMarket)
	s, ok := j.(interface {
		Schedule() (string, string, string, time.Duration)
		After() []string
	})
	if !ok {
		t.Fatal("the data_check instance has no After")
	}
	if cal, _, _, off := s.Schedule(); cal != "XTKS" || off != 120*time.Minute {
		t.Errorf("schedule %s %v, want XTKS 2h", cal, off)
	}
	if got := s.After(); !slices.Equal(got, jpMarket.After) {
		t.Errorf("After() = %v, want %v", got, jpMarket.After)
	}
}
