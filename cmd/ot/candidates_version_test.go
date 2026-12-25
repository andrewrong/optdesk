package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/compute/optionnotice"
	"github.com/andrewrong/optdesk/internal/compute/ruleparam"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/candidatecur"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
	"github.com/andrewrong/optdesk/internal/store/ownerset"
	"github.com/andrewrong/optdesk/internal/store/runview"
	"github.com/andrewrong/optdesk/internal/store/underlying"
)

// versionWorld is the data behind one site: every input a test changes, and the failures it injects. The requests of
// a test are sequential, so it needs no lock.
type versionWorld struct {
	now        time.Time
	computedAt time.Time
	spot       contracts.SpotPrice
	cash       string
	// fetchedAt is when the account was fetched.
	fetchedAt time.Time
	owner     []ownerset.Param
	requests  []jobrequest.Row
	runs      []runview.Row
	planned   []contracts.OptionOpenItem
	openRows  []contracts.OptionOpen
	days      *markedDays
	valuation *fakeValuationStore
	candCur   candidatecur.Reader
	// catalog are the underlying ids with option rows, which symbols are looked up in; closes are the stored closes by id.
	catalog   []int64
	closes    map[int64]string
	positions []store.Position
	// openShift moves the open of every session. A calendar holds the rows it was made with.
	openShift time.Duration
	// duringBuild is how long the next read of the candidates takes.
	duringBuild time.Duration

	requestsErr, openErr, spotErr error
	builds                        int
}

func (w *versionWorld) Now() time.Time { return w.now }

type vwCands struct{ w *versionWorld }

func (c vwCands) Candidates(ctx context.Context, day contracts.Day, kind string) ([]store.Candidate, error) {
	rows, err := demoCandidates{}.Candidates(ctx, day, kind)
	for i := range rows {
		rows[i].ComputedAt = c.w.computedAt
		spot := "101.00"
		rows[i].Expiry, rows[i].Spot = "2026-12-18", &spot
	}
	c.w.now = c.w.now.Add(c.w.duringBuild)
	c.w.duringBuild = 0
	return rows, err
}

type vwNames struct{}

// InstrumentNames names both ids of DEMO, the old one 1 and the new one 5.
func (vwNames) InstrumentNames(_ context.Context, ids []int64) ([]store.InstrumentName, error) {
	var out []store.InstrumentName
	for _, id := range ids {
		if id == 1 || id == 5 {
			out = append(out, store.InstrumentName{InstrumentID: id, Name: "DEMO", Type: "stock"})
		}
	}
	return out, nil
}

type vwCatalog struct {
	store.OptionEodCatalog
	w *versionWorld
}

func (c vwCatalog) OptionEodLatest(context.Context, contracts.Day) ([]store.OptionEodLatest, error) {
	var out []store.OptionEodLatest
	for _, id := range c.w.catalog {
		out = append(out, store.OptionEodLatest{UnderlyingID: id})
	}
	return out, nil
}

type vwBars struct {
	w *versionWorld
}

func (b vwBars) PriceBars(_ context.Context, id int64, _ string, _, _ contracts.Day) ([]contracts.PriceBar, error) {
	if c := b.w.closes[id]; c != "" {
		return []contracts.PriceBar{{Close: c}}, nil
	}
	return nil, nil
}

func (b vwBars) SpotPrice(context.Context, int64) (contracts.SpotPrice, bool, error) {
	return b.w.spot, true, b.w.spotErr
}

type vwSessions struct{ store.SessionDayReader }

type vwUnderlyings struct{ underlying.Reader }

func (vwUnderlyings) Current(context.Context) ([]underlying.Row, error) {
	return []underlying.Row{{Symbol: "DEMO", Market: "US"}}, nil
}

type vwAccount struct {
	store.AccountReader
	w *versionWorld
}

func (a vwAccount) Values(_ context.Context, alias, day string) ([]store.AccountValue, error) {
	return []store.AccountValue{
		{Alias: alias, SessionDay: day, CapturedAt: a.w.fetchedAt, Tag: "TotalCashValue", Value: a.w.cash, Currency: "USD"},
		{Alias: alias, SessionDay: day, CapturedAt: a.w.fetchedAt, Tag: "NetLiquidation", Value: "200000", Currency: "USD"},
	}, nil
}

func (a vwAccount) Positions(context.Context, string, string) ([]store.Position, error) {
	return a.w.positions, nil
}

type vwOwner struct {
	ownerset.Reader
	w *versionWorld
}

func (o vwOwner) Params(context.Context, time.Time) ([]ownerset.Param, error) { return o.w.owner, nil }

type vwRequests struct {
	jobrequest.Reader
	w *versionWorld
}

func (r vwRequests) Recent(context.Context, int) ([]jobrequest.Row, error) {
	return r.w.requests, r.w.requestsErr
}

type vwRuns struct {
	runview.Reader
	w *versionWorld
}

func (r vwRuns) RunsOn(context.Context, contracts.Day) ([]runview.Row, error) { return r.w.runs, nil }

type vwPlan struct{ w *versionWorld }

func (vwPlan) PutPlan(context.Context, []contracts.OptionOpenItem) error { return nil }

func (p vwPlan) Plan(context.Context, contracts.Day, string, ...int64) ([]contracts.OptionOpenItem, error) {
	return p.w.planned, nil
}

type vwOpen struct{ w *versionWorld }

func (o vwOpen) OptionOpen(context.Context, contracts.Day) ([]contracts.OptionOpen, error) {
	return o.w.openRows, o.w.openErr
}

func newVersionWorld() *versionWorld {
	at := time.Date(2026, 11, 5, 15, 0, 0, 0, time.UTC) // Thursday, in session
	return &versionWorld{
		now: at, computedAt: at.Add(-30 * time.Minute), cash: "100000", fetchedAt: at.Add(-time.Hour),
		spot:      contracts.SpotPrice{InstrumentID: 1, Price: 101.25, Currency: "USD", ReceivedAt: at.Add(-time.Minute)},
		planned:   []contracts.OptionOpenItem{{InstrumentID: 101}},
		days:      newMarkedDays(),
		valuation: newFakeValuation(),
		catalog:   []int64{1},
		closes:    map[int64]string{1: "90", 5: "95"},
		positions: []store.Position{{Symbol: "DEMO"}},
	}
}

// handler is the site over the world, with the real page builder, counting its calls.
func (w *versionWorld) handler(t *testing.T) http.Handler {
	t.Helper()
	a, _ := testApp(t, "")
	a.profile.Name = "real"
	a.deps.newRuleParams = ruleparam.New
	a.deps.newCalendar = func(clock.SessionSource) clock.Calendar { return shiftedCal{by: w.openShift} }
	a.deps.newOptionNotices, a.deps.noticeParams = optionnotice.New, optionnotice.DefaultParams
	a.deps.optionCandidatesPage = func(zone *time.Location, runID, buildID, scope string, r candidateReaders) pages.Page {
		p := newOptionCandidatesPage(zone, runID, buildID, scope, r)
		build := p.Build
		p.Build = func(ctx context.Context, s store.SeriesReader, day contracts.Day, at time.Time) ([]byte, error) {
			w.builds++
			return build(ctx, s, day, at)
		}
		return p
	}
	rd := siteReaders{
		series: demoReader{}, cands: vwCands{w}, names: vwNames{}, view: demoView{}, terms: demoOption{}, days: w.days,
		chains: newChainCache(a.log), catalog: vwCatalog{w: w}, bars: vwBars{w}, sessions: vwSessions{},
		underlying: vwUnderlyings{}, candCur: w.candCur, account: vwAccount{w: w}, aliases: []string{"a"}, owner: vwOwner{w: w}, jobReq: vwRequests{w: w},
		plan: vwPlan{w}, open: vwOpen{w}, ext: map[string]any{siteValuationKey: w.valuation, siteOpsTodayKey: runview.Reader(vwRuns{w: w})},
	}
	return siteHandler(a, w, "", rd, echoHandler, http.NotFoundHandler())
}

type shiftedCal struct {
	sessionCal
	by time.Duration
}

func (c shiftedCal) Session(ctx context.Context, id string, d contracts.Day) (clock.Session, error) {
	s, err := c.sessionCal.Session(ctx, id, d)
	s.OpenAt = s.OpenAt.Add(c.by)
	return s, err
}

func versionGet(t *testing.T, h http.Handler, target, ifNoneMatch string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
	if ifNoneMatch != "" {
		req.Header.Set("If-None-Match", ifNoneMatch)
	}
	h.ServeHTTP(rec, req)
	return rec
}

const versionTarget = "/" + siteCandidatesRoute

// firstETag gets the page once and returns its ETag.
func firstETag(t *testing.T, h http.Handler) string {
	t.Helper()
	rec := versionGet(t, h, versionTarget, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("first get: %d %s", rec.Code, rec.Body)
	}
	tag := rec.Header().Get("ETag")
	if tag == "" {
		t.Fatal("first get has no ETag")
	}
	return tag
}

// covers: A1
func TestCandidatesNotModifiedSkipsBuild(t *testing.T) {
	t.Parallel()
	w := newVersionWorld()
	h := w.handler(t)
	tag := firstETag(t, h)
	w.now = w.now.Add(20 * time.Second) // the time passes, nothing the page shows changes
	for _, inm := range []string{tag, `"other", ` + tag, strings.TrimPrefix(tag, "W/")} {
		rec := versionGet(t, h, versionTarget, inm)
		if rec.Code != http.StatusNotModified || rec.Body.Len() != 0 || rec.Header().Get("ETag") != tag {
			t.Errorf("If-None-Match %s: %d, %d bytes, ETag %q", inm, rec.Code, rec.Body.Len(), rec.Header().Get("ETag"))
		}
	}
	if w.builds != 1 {
		t.Errorf("builds = %d, want 1", w.builds)
	}
}

// covers: A2
func TestCandidatesVersionChangesWithEachInput(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		change func(w *versionWorld)
		target string
	}{
		"candidates computed": {change: func(w *versionWorld) { w.computedAt = w.computedAt.Add(time.Minute) }},
		"chain written":       {change: func(w *versionWorld) { w.days.marks[1][cacheDay3] = "b" }},
		"price updated": {change: func(w *versionWorld) {
			w.spot.Price, w.spot.ReceivedAt = 102.5, w.spot.ReceivedAt.Add(30*time.Second)
		}},
		"account fetched": {change: func(w *versionWorld) { w.cash = "90000" }},
		"owner setting":   {change: func(w *versionWorld) { w.owner = []ownerset.Param{{Key: "put_delta_max", Value: "0.2"}} }},
		"valuation": {change: func(w *versionWorld) {
			w.valuation.rvers = append(w.valuation.rvers, w.valuation.rvers[0])
			w.valuation.rvers[1].EffectiveDate = "2026-11-01"
		}},
		"re-capture request": {change: func(w *versionWorld) {
			w.requests = []jobrequest.Row{{Request: jobrequest.Request{JobID: "option_recapture", Day: "2026-11-05"},
				State: jobrequest.StateRunning}}
		}},
		"scan progress": {change: func(w *versionWorld) {
			w.openRows = []contracts.OptionOpen{{InstrumentID: 101, ReceivedAt: w.now, Status: openRowOK}}
		}},
		"query":    {change: func(*versionWorld) {}, target: versionTarget + "?company=1"},
		"page day": {change: func(w *versionWorld) { w.now = w.now.Add(24 * time.Hour) }},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newVersionWorld()
			h := w.handler(t)
			tag := firstETag(t, h)
			if rec := versionGet(t, h, versionTarget, tag); rec.Code != http.StatusNotModified {
				t.Fatalf("before the change: %d", rec.Code)
			}
			tc.change(w)
			target := tc.target
			if target == "" {
				target = versionTarget
			}
			rec := versionGet(t, h, target, tag)
			if got := rec.Header().Get("ETag"); rec.Code != http.StatusOK || got == "" || got == tag {
				t.Errorf("after the change: %d, ETag %q, before %q", rec.Code, got, tag)
			}
			if w.builds != 2 {
				t.Errorf("builds = %d, want 2", w.builds)
			}
		})
	}
}

// The instrument id of a symbol and the calendar rows are looked up inside other reads; a later build looks them up
// again, so the version must too.
// covers: A2
func TestCandidatesVersionChangesWithEachInputLookedUp(t *testing.T) {
	t.Parallel()
	tests := map[string]struct{ before, change func(w *versionWorld) }{
		"price of a symbol the catalog gains": {
			before: func(w *versionWorld) { w.catalog, w.positions = nil, nil },
			change: func(w *versionWorld) { w.catalog = []int64{1} },
		},
		"close of a symbol with a new id": {change: func(w *versionWorld) { w.catalog = []int64{5} }},
		"market calendar":                 {change: func(w *versionWorld) { w.openShift = time.Minute }},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newVersionWorld()
			if tc.before != nil {
				tc.before(w)
			}
			h := w.handler(t)
			tag := firstETag(t, h)
			if rec := versionGet(t, h, versionTarget, tag); rec.Code != http.StatusNotModified {
				t.Fatalf("before the change: %d", rec.Code)
			}
			tc.change(w)
			rec := versionGet(t, h, versionTarget, tag)
			if got := rec.Header().Get("ETag"); rec.Code != http.StatusOK || got == "" || got == tag {
				t.Errorf("after the change: %d, ETag %q, before %q", rec.Code, got, tag)
			}
		})
	}
}

// A build that starts before the rows of the day are expected and ends after shows the old expected day, so its
// version must not pass for the current one.
// covers: A2
func TestCandidatesVersionChangesWithEachInputDuringBuild(t *testing.T) {
	t.Parallel()
	w := newVersionWorld()
	w.now = time.Date(2026, 11, 5, 13, 34, 59, 0, time.UTC)
	w.spot.ReceivedAt, w.duringBuild = w.now, 2*time.Second
	h := w.handler(t)
	tag := firstETag(t, h)
	rec := versionGet(t, h, versionTarget, tag)
	if got := rec.Header().Get("ETag"); rec.Code != http.StatusOK || got == "" || got == tag {
		t.Errorf("after the build: %d, ETag %q, before %q", rec.Code, got, tag)
	}
}

// covers: A3
func TestCandidatesVersionErrorBuilds(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	tests := map[string]func(w *versionWorld){
		"re-capture requests": func(w *versionWorld) { w.requestsErr = boom },
		"open rows":           func(w *versionWorld) { w.openErr = boom },
		"price":               func(w *versionWorld) { w.spotErr = boom },
		"chain marks":         func(w *versionWorld) { w.days.markErr = boom },
	}
	for name, fail := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newVersionWorld()
			h := w.handler(t)
			tag := firstETag(t, h)
			fail(w)
			for i := range 2 {
				rec := versionGet(t, h, versionTarget, tag)
				if rec.Code != http.StatusOK || rec.Header().Get("ETag") != "" || rec.Body.Len() == 0 {
					t.Errorf("get %d: %d, ETag %q", i, rec.Code, rec.Header().Get("ETag"))
				}
			}
			if w.builds != 3 {
				t.Errorf("builds = %d, want 3", w.builds)
			}
		})
	}
}

// covers: A4
func TestCandidatesVersionChangesWhenPriceGoesStale(t *testing.T) {
	t.Parallel()
	w := newVersionWorld()
	h := w.handler(t)
	tag := firstETag(t, h)
	w.now = w.spot.ReceivedAt.Add(3 * time.Minute) // still fresh
	if rec := versionGet(t, h, versionTarget, tag); rec.Code != http.StatusNotModified {
		t.Fatalf("at the age limit: %d", rec.Code)
	}
	w.now = w.now.Add(time.Second)
	rec := versionGet(t, h, versionTarget, tag)
	if got := rec.Header().Get("ETag"); rec.Code != http.StatusOK || got == "" || got == tag {
		t.Errorf("past the age limit: %d, ETag %q, before %q", rec.Code, got, tag)
	}
}

// covers: A2
func TestCandidatesVersionChangesWithEachInputOfTime(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		before  time.Time
		candCur bool
	}{
		// The calendar opens at 13:30 UTC; the rows of the day are expected from five minutes later.
		"expected day": {before: time.Date(2026, 11, 5, 13, 34, 59, 0, time.UTC)},
		// The page opens the yen tab until 15:30 in the page zone.
		"default tab": {before: time.Date(2026, 11, 5, 15, 29, 59, 0, time.UTC), candCur: true},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newVersionWorld()
			w.now, w.spot.ReceivedAt = tc.before, tc.before
			if tc.candCur {
				w.candCur = jpReader{}
			}
			h := w.handler(t)
			tag := firstETag(t, h)
			w.now = w.now.Add(time.Second)
			rec := versionGet(t, h, versionTarget, tag)
			if got := rec.Header().Get("ETag"); rec.Code != http.StatusOK || got == "" || got == tag {
				t.Errorf("%d, ETag %q, before %q", rec.Code, got, tag)
			}
		})
	}
}

// Jobs that the page does not show run every minute; only what it shows may change the version.
// covers: A1
func TestCandidatesNotModifiedByOtherJobs(t *testing.T) {
	t.Parallel()
	w := newVersionWorld()
	h := w.handler(t)
	tag := firstETag(t, h)
	w.runs = []runview.Row{{Dataset: "obs.spot_price", Key: "DEMO", Status: "ok"}}
	w.requests = []jobrequest.Row{{Request: jobrequest.Request{JobID: "fred_series", Day: "2026-11-05"}, State: jobrequest.StateRunning}}
	if rec := versionGet(t, h, versionTarget, tag); rec.Code != http.StatusNotModified {
		t.Errorf("another job's run and request: %d", rec.Code)
	}
}
