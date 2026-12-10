package computefigures

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/compute/own"
	"github.com/andrewrong/optdesk/internal/compute/rules"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/store"
)

// instrumentsFake places instrument ids by currency.
type instrumentsFake map[int64]string

func (m instrumentsFake) Instruments(_ context.Context, ids []int64) ([]store.Instrument, error) {
	var out []store.Instrument
	for _, id := range ids {
		if cur, ok := m[id]; ok {
			out = append(out, store.Instrument{ID: id, Spec: store.InstrumentSpec{Type: "stock", Currency: cur}})
		}
	}
	return out, nil
}

var (
	usMarket = shared.Market{ID: "compute_figures", Calendar: "XNYS", Zone: "America/New_York", Offset: 20 * time.Minute,
		Calendars: []string{"XNYS", "XTKS"}, After: []string{"option_eod", "quote_snapshot"}, Rest: true}
	jpMarket = shared.Market{ID: "compute_figures_jp", Calendar: "XTKS", Zone: "Asia/Tokyo", Offset: 20 * time.Minute,
		Calendars: []string{"XNYS", "XTKS"}, After: []string{"option_eod_jp"}}
)

// twoMarketWorld is world() plus the Tokyo name 7203 (id 2) with option rows on the day.
func twoMarketWorld() *fx {
	f := world()
	f.latest = append(f.latest, store.OptionEodLatest{UnderlyingID: 2, SessionDay: dayD})
	f.names[2] = "7203"
	f.eod[2] = []contracts.OptionEod{{InstrumentID: 200, UnderlyingID: 2, Status: 1, ReceivedAt: closeD, SessionDay: dateOf(dayD)}}
	return f
}

func marketJob(t *testing.T, f *fx, m shared.Market) contracts.Job {
	t.Helper()
	st := f.stores()
	st.Instruments = instrumentsFake{1: "USD", 2: "JPY"}
	j, err := New(st, newFigs(), rules.New(), own.NewUnits(), own.NewSeriesOps(), clockwork.NewFakeClockAt(closeD.Add(20*time.Minute)))
	if err != nil {
		t.Fatal(err)
	}
	if j, err = WithMarket(j, m); err != nil {
		t.Fatal(err)
	}
	return j
}

func subjectsOf(keys []contracts.ExpectedKey) []string {
	var out []string
	for _, k := range keys {
		out = append(out, k.SubjectKey)
	}
	return out
}

// covers: A1
func TestMarketInstancePlansOnlyItsNames(t *testing.T) {
	t.Parallel()
	us := plan(t, marketJob(t, twoMarketWorld(), usMarket))
	jp := plan(t, marketJob(t, twoMarketWorld(), jpMarket))
	if len(jp) == 0 {
		t.Fatal("the Tokyo instance plans no key")
	}
	for _, k := range jp {
		if !strings.HasSuffix(k.SubjectKey, "|underlying|7203") && !strings.HasSuffix(k.SubjectKey, "|underlying|N225") {
			t.Errorf("the Tokyo instance plans %q, want only keys of 7203 and N225", k.SubjectKey)
		}
	}
	for _, s := range subjectsOf(us) {
		if strings.HasSuffix(s, "|7203") {
			t.Errorf("the US instance plans %q, a Tokyo name", s)
		}
	}
	if !slices.ContainsFunc(subjectsOf(us), func(s string) bool { return strings.HasSuffix(s, "|underlying|SPY") }) ||
		!slices.ContainsFunc(subjectsOf(us), func(s string) bool { return strings.Contains(s, "|market|") }) {
		t.Errorf("the US instance keeps the US names and the market-wide series, plans %v", subjectsOf(us))
	}
}

// covers: A1
func TestMarketInstanceRunLeavesOtherMarketAlone(t *testing.T) {
	t.Parallel()
	f := twoMarketWorld()
	res := runAll(t, marketJob(t, f, jpMarket))
	if res.Err != nil && res.Usable == 0 && res.Returned == 0 {
		t.Fatalf("run: %+v", res)
	}
	for _, r := range f.readings {
		if r.Subject != "7203" && r.Subject != "N225" {
			t.Errorf("the Tokyo instance stored %s of %s, want only 7203 and N225", r.Name, r.Subject)
		}
	}
	if len(f.readings) == 0 {
		t.Error("the Tokyo instance stored no reading for 7203")
	}
}

// covers: A1
func TestMarketInstanceScheduleAndAfter(t *testing.T) {
	t.Parallel()
	type sched interface {
		Schedule() (string, string, string, time.Duration)
		After() []string
	}
	us, jp := marketJob(t, world(), usMarket), marketJob(t, world(), jpMarket)
	if us.ID() != "compute_figures" || jp.ID() != "compute_figures_jp" {
		t.Fatalf("ids %q %q", us.ID(), jp.ID())
	}
	if cal, _, _, off := jp.(sched).Schedule(); cal != "XTKS" || off != 20*time.Minute {
		t.Errorf("Tokyo schedule %s %v, want XTKS 20m", cal, off)
	}
	if got := jp.(sched).After(); !slices.Equal(got, []string{"option_eod_jp"}) {
		t.Errorf("Tokyo After() = %v, want [option_eod_jp]", got)
	}
	if got := us.(sched).After(); !slices.Equal(got, []string{"option_eod", "quote_snapshot"}) {
		t.Errorf("US After() = %v, want [option_eod quote_snapshot]", got)
	}
}
