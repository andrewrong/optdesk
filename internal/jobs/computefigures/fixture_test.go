package computefigures

import (
	"context"
	"sort"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/own"
	"github.com/andrewrong/optdesk/internal/compute/rules"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/readingkey"
)

const (
	dayD = contracts.Day("2026-11-06")
	dayE = contracts.Day("2026-12-04")
)

var closeD = time.Date(2026, 11, 6, 21, 0, 0, 0, time.UTC)

// fx is one fake of every store the job reads and writes.
type fx struct {
	latest     []store.OptionEodLatest
	eod        map[int64][]contracts.OptionEod
	terms      map[int64]store.OptionTerms
	termsCalls [][]int64
	names      map[int64]string
	sessions   []contracts.SessionDay
	series     map[string][]contracts.SeriesPoint
	readings   []contracts.ReadingRecord
	inserts    int
	upserted   []contracts.ReadingRecord
}

func newFx() *fx {
	return &fx{eod: map[int64][]contracts.OptionEod{}, terms: map[int64]store.OptionTerms{}, names: map[int64]string{},
		series: map[string][]contracts.SeriesPoint{}}
}

func (f *fx) stores() ComputeStores {
	return ComputeStores{Catalog: f, OptionEod: f, Terms: f, Names: f, SessionDays: f, Series: f, Readings: f}
}

func (f *fx) OptionEodLatest(context.Context, contracts.Day) ([]store.OptionEodLatest, error) {
	return f.latest, nil
}

func (f *fx) OptionEod(_ context.Context, id int64, from, to contracts.Day) ([]contracts.OptionEod, error) {
	var out []contracts.OptionEod
	for _, r := range f.eod[id] {
		if d := dayOf(r.SessionDay); d >= from && d <= to {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fx) OptionTerms(_ context.Context, ids []int64) ([]store.OptionTerms, error) {
	f.termsCalls = append(f.termsCalls, ids)
	var out []store.OptionTerms
	for _, id := range ids {
		if t, ok := f.terms[id]; ok {
			out = append(out, t)
		}
	}
	return out, nil
}

func (f *fx) InstrumentNames(_ context.Context, ids []int64) ([]store.InstrumentName, error) {
	var out []store.InstrumentName
	for _, id := range ids {
		if n, ok := f.names[id]; ok {
			out = append(out, store.InstrumentName{InstrumentID: id, Name: n})
		}
	}
	return out, nil
}

func (f *fx) SessionDays(_ context.Context, _ string, from, to contracts.Day) ([]contracts.SessionDay, error) {
	var out []contracts.SessionDay
	for _, s := range f.sessions {
		if d := dayOf(s.SessionDay); d >= from && d <= to {
			out = append(out, s)
		}
	}
	return out, nil
}

func (f *fx) SeriesPoints(_ context.Context, id string, from, to contracts.Day) ([]contracts.SeriesPoint, error) {
	var out []contracts.SeriesPoint
	for _, p := range f.series[id] {
		if d := dayOf(p.ObservationDate); d >= from && d <= to {
			out = append(out, p)
		}
	}
	return out, nil
}

func (f *fx) LatestReadings(_ context.Context, name, kind, subj string, from, to contracts.Day) ([]contracts.ReadingRecord, error) {
	newest := map[contracts.Day]contracts.ReadingRecord{}
	for _, r := range f.readings {
		d := dayOf(r.Day)
		if r.Name != name || r.SubjectKind != kind || r.Subject != subj || d < from || d > to {
			continue
		}
		if old, ok := newest[d]; !ok || r.Version > old.Version || (r.Version == old.Version && r.Rev > old.Rev) {
			newest[d] = r
		}
	}
	var out []contracts.ReadingRecord
	for _, r := range newest {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return dayOf(out[i].Day) < dayOf(out[j].Day) })
	return out, nil
}

func (f *fx) InsertReadings(_ context.Context, rows []contracts.ReadingRecord) (int, error) {
	f.readings = append(f.readings, rows...)
	f.inserts += len(rows)
	return len(rows), nil
}

func (f *fx) UpsertReadings(_ context.Context, rows []contracts.ReadingRecord) (readingkey.WriteCount, error) {
	f.readings = append(f.readings, rows...)
	f.inserts += len(rows)
	f.upserted = append(f.upserted, rows...)
	return readingkey.WriteCount{Written: len(rows)}, nil
}

func (f *fx) Close() error { return nil }

func (f *fx) addSession(day contracts.Day, isSession bool, open, closeAt time.Time) {
	f.sessions = append(f.sessions, contracts.SessionDay{CalendarID: "XNYS", SessionDay: dateOf(day), IsSession: isSession,
		OpenAt: open, CloseAt: closeAt})
}

func (f *fx) addRate(day contracts.Day, percent float64) {
	f.addPoint("DGS3MO", day, percent)
}

func (f *fx) addPoint(series string, day contracts.Day, v float64) {
	f.series[series] = append(f.series[series], contracts.SeriesPoint{SeriesID: series, ObservationDate: dateOf(day),
		RealtimeStart: dateOf(day), RealtimeEnd: dateOf(day), Status: "present", Value: new(v)})
}

func eodRow(inst int, bid, ask *float64, iv *float64, at time.Time) contracts.OptionEod {
	return contracts.OptionEod{InstrumentID: inst, UnderlyingID: 1, Status: 1, Bid: bid, Ask: ask, IvDecimal: iv,
		ReceivedAt: at, SessionDay: dateOf(dayD)}
}

func (f *fx) addOption(inst int, right, strike string, expiry contracts.Day, row contracts.OptionEod) {
	f.eod[1] = append(f.eod[1], row)
	f.terms[int64(inst)] = store.OptionTerms{InstrumentID: int64(inst), Right: right, Strike: strike, ExpirationDate: expiry,
		SettlementType: "PM"}
}

// world has SPY (id 1) with a call and a put at 500 expiring on dayE, sessions for both days and a rate of the day.
func world() *fx {
	f := newFx()
	f.latest = []store.OptionEodLatest{{UnderlyingID: 1, SessionDay: dayD}}
	f.names[1] = "SPY"
	f.addSession(dayD, true, closeD.Add(-6*time.Hour-30*time.Minute), closeD)
	f.addSession(dayE, true, closeD.AddDate(0, 0, 28).Add(-6*time.Hour-30*time.Minute), closeD.AddDate(0, 0, 28))
	at := closeD.Add(time.Minute)
	f.addOption(100, "C", "500", dayE, eodRow(100, new(float64(9)), new(float64(11)), new(0.21), at))
	f.addOption(101, "P", "500", dayE, eodRow(101, new(float64(8)), new(float64(10)), new(0.19), at))
	f.addRate(dayD, 4)
	return f
}
func tagOf(r contracts.ReadingRecord, name string) string {
	for _, p := range r.Parameters {
		if p.Param == name && p.ValueTag != nil {
			return *p.ValueTag
		}
	}
	return ""
}

func newJob(t *testing.T, f *fx, figs compute.Figures) contracts.Job {
	t.Helper()
	j, err := New(f.stores(), figs, rules.New(), own.NewUnits(), own.NewSeriesOps(), clockwork.NewFakeClockAt(closeD.Add(20*time.Minute)))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return j
}
