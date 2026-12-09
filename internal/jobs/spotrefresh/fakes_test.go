package spotrefresh

import (
	"context"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/store"
)

// testManifest: a small line cap (4 lines, 2 per call, so 2 calls at a time) and three markets that differ only
// in calendar, zone and lunch break.
const testManifest = `
version = 1
interval_minutes = 1
line_cap = 4
chunk = 2
round_seconds = 50
close_delay_minutes = 1

[[market]]
market = "US"
calendar = "XNYS"
zone = "America/New_York"
span_minutes = 391

[[market]]
market = "JP"
calendar = "XTKS"
zone = "Asia/Tokyo"
lunch_break = ["1130", "1230"]
span_minutes = 391

[[market]]
market = "EU"
calendar = "XETR"
zone = "Europe/Berlin"
span_minutes = 511
`

const testDay = "2026-12-09"

func at(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

type stepClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *stepClock) Now() time.Time  { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *stepClock) set(t time.Time) { c.mu.Lock(); c.t = t; c.mu.Unlock() }

// fakeCal answers the sessions it is given by calendar id; a day not listed is not a session.
type fakeCal struct{ days map[string]clock.Session }

func (f fakeCal) Session(_ context.Context, id string, day contracts.Day) (clock.Session, error) {
	s, ok := f.days[id+"|"+string(day)]
	if !ok {
		return clock.Session{CalendarID: id, Day: day}, nil
	}
	return s, nil
}

func (f fakeCal) NextSession(context.Context, string, contracts.Day) (clock.Session, error) {
	return clock.Session{}, nil
}

func session(id, open, closeAt string, t *testing.T) (string, clock.Session) {
	return id + "|" + testDay, clock.Session{CalendarID: id, Day: testDay, IsSession: true, OpenAt: at(t, open), CloseAt: at(t, closeAt)}
}

// testCal: 2026-12-09 is a session of XNYS (09:30 to 16:00 ET), XTKS (09:00 to 15:30 JST) and XETR (09:00 to 17:30 CET).
func testCal(t *testing.T) fakeCal {
	t.Helper()
	days := map[string]clock.Session{}
	for _, s := range [][3]string{
		{"XNYS", "2026-12-09T14:30:00Z", "2026-12-09T21:00:00Z"},
		{"XTKS", "2026-12-09T00:00:00Z", "2026-12-09T06:30:00Z"},
		{"XETR", "2026-12-09T08:00:00Z", "2026-12-09T16:30:00Z"},
	} {
		k, v := session(s[0], s[1], s[2], t)
		days[k] = v
	}
	return fakeCal{days: days}
}

// fakeBroker answers Snapshot from last prices by symbol; a symbol without an entry answers with no last price.
// It records the symbols of every call and the most contracts in flight at once.
type fakeBroker struct {
	broker.Broker
	mu       sync.Mutex
	last     map[string]float64
	calls    [][]string
	inFlight int
	maxLines int
	enter    func()
}

func (b *fakeBroker) Snapshot(_ context.Context, kind broker.Kind, cs []broker.Contract) ([]broker.Quote, error) {
	b.mu.Lock()
	b.inFlight += len(cs)
	b.maxLines = max(b.maxLines, b.inFlight)
	syms := make([]string, len(cs))
	for i, c := range cs {
		syms[i] = c.Symbol
	}
	b.calls = append(b.calls, syms)
	enter := b.enter
	b.mu.Unlock()
	if enter != nil {
		enter()
	}
	defer func() { b.mu.Lock(); b.inFlight -= len(cs); b.mu.Unlock() }()
	out := make([]broker.Quote, len(cs))
	for i, c := range cs {
		q := broker.Quote{Contract: c, Status: broker.StatusPartial, ReceivedAt: at0}
		if p, ok := b.lastOf(c.Symbol); ok {
			q.Last = &p
		}
		out[i] = q
	}
	return out, nil
}

var at0 = time.Date(2026, 12, 9, 15, 0, 20, 0, time.UTC)

func (b *fakeBroker) lastOf(sym string) (float64, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	p, ok := b.last[sym]
	return p, ok
}

func (b *fakeBroker) setLast(sym string, p float64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.last[sym] = p
}

// asked is the sorted symbols of every call so far.
func (b *fakeBroker) asked() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []string
	for _, c := range b.calls {
		out = append(out, c...)
	}
	sort.Strings(out)
	return out
}

func (b *fakeBroker) callCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.calls)
}

type fakeResolver struct {
	mu  sync.Mutex
	ids map[string]int64
}

func (r *fakeResolver) ResolveInstrument(_ context.Context, k store.Identifier, _ store.InstrumentSpec, _ []store.Identifier) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if id, ok := r.ids[k.Value]; ok {
		return id, nil
	}
	id := int64(len(r.ids) + 1)
	r.ids[k.Value] = id
	return id, nil
}

// fakeWriter keeps one row per instrument, as the table does.
type fakeWriter struct {
	mu    sync.Mutex
	rows  map[int]contracts.SpotPrice
	calls int
}

func (w *fakeWriter) UpsertSpotPrices(_ context.Context, rows []contracts.SpotPrice) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.calls++
	for _, r := range rows {
		w.rows[r.InstrumentID] = r
	}
	return nil
}

func (w *fakeWriter) row(id int) (contracts.SpotPrice, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	r, ok := w.rows[id]
	return r, ok
}

func (w *fakeWriter) count() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.rows)
}

type fakeLister struct{ entries []jobs.WatchEntry }

func (l fakeLister) Entries(context.Context) ([]jobs.WatchEntry, error) { return l.entries, nil }

// entry is a watch-list entry; conid is its con id and doubles as the key the resolver hands an id for.
func entry(market, sec, symbol, ccy string, conid int64) jobs.WatchEntry {
	return jobs.WatchEntry{Market: market, Contract: broker.Contract{SecType: sec, Symbol: symbol, Currency: ccy, ConID: conid}}
}

type rig struct {
	jobs map[string]contracts.Job // by market
	clk  *stepClock
	b    *fakeBroker
	w    *fakeWriter
	res  *fakeResolver
}

// newRig builds the jobs of testManifest over fakes; the clock starts at start.
func newRig(t *testing.T, start string, entries []jobs.WatchEntry, last map[string]float64) *rig {
	t.Helper()
	r := &rig{
		clk: &stepClock{t: at(t, start)},
		b:   &fakeBroker{last: last},
		w:   &fakeWriter{rows: map[int]contracts.SpotPrice{}},
		res: &fakeResolver{ids: map[string]int64{}},
	}
	js, err := build([]byte(testManifest), Deps{Broker: r.b, Calendar: testCal(t), Resolver: r.res, Writer: r.w, Lister: fakeLister{entries}, Clock: r.clk})
	if err != nil {
		t.Fatal(err)
	}
	r.jobs = map[string]contracts.Job{}
	for _, j := range js {
		r.jobs[j.ID()[len(IDPrefix):]] = j
	}
	return r
}

// run runs the key of the slot of the job of market (market in lower case) at the current time of the clock.
func (r *rig) run(t *testing.T, market, slot string) contracts.JobResult {
	t.Helper()
	return r.jobs[market].Run(context.Background(), testDay, []contracts.ExpectedKey{{DatasetID: DatasetID, SubjectKey: slot}})
}

// hasKey is whether the plan of the market on testDay holds the slot.
func (r *rig) hasKey(t *testing.T, market, slot string) bool {
	t.Helper()
	keys, _, err := r.jobs[market].Plan(context.Background(), testDay)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range keys {
		if k.SubjectKey == slot {
			return true
		}
	}
	return false
}
