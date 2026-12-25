package main

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/option_candidates_page"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/optionday"
)

const (
	cacheDay1 contracts.Day = "2026-11-03"
	cacheDay2 contracts.Day = "2026-11-04"
	cacheDay3 contracts.Day = "2026-11-05"
)

// markedDays is a DayReader with version marks; it counts the chain reads of each underlying. A non-nil gate holds
// every chain read until it is closed.
type markedDays struct {
	optionday.DayReader
	mu      sync.Mutex
	marks   map[int64]map[contracts.Day]string
	markErr error
	readErr error
	reads   map[int64]int
	gate    chan struct{}
}

func newMarkedDays() *markedDays {
	d := &markedDays{marks: map[int64]map[contracts.Day]string{}, reads: map[int64]int{}}
	for _, u := range []int64{1, 2} {
		d.marks[u] = map[contracts.Day]string{cacheDay1: "a", cacheDay2: "a", cacheDay3: "a"}
	}
	return d
}

func (d *markedDays) Close() error { return nil }

func (d *markedDays) ChainMarks(context.Context) (map[int64]map[contracts.Day]string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.markErr != nil {
		return nil, d.markErr
	}
	out := map[int64]map[contracts.Day]string{}
	for u, m := range d.marks {
		out[u] = maps.Clone(m)
	}
	return out, nil
}

func (d *markedDays) ChainDay(_ context.Context, u int64, _ contracts.Day) ([]optionday.Day, error) {
	d.mu.Lock()
	d.reads[u]++
	gate, err := d.gate, d.readErr
	d.mu.Unlock()
	if gate != nil {
		<-gate
	}
	if err != nil {
		return nil, err
	}
	return chainRows(2), nil
}

func (d *markedDays) read(u int64) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.reads[u]
}

// countedTerms is chainTerms as a store that counts its calls.
type countedTerms struct {
	store.OptionTermsStore
	inner chainTerms
	mu    sync.Mutex
	calls int
}

func (c *countedTerms) OptionTerms(ctx context.Context, ids []int64) ([]store.OptionTerms, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	return c.inner.OptionTerms(ctx, ids)
}

func (c *countedTerms) Close() error { return nil }

func (c *countedTerms) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls
}

// chainSite is the production wiring of the site over days and terms: the readers openSiteReaders opens, and the
// ATM function of one page request of the site handler.
func chainSite(t *testing.T, days *markedDays, terms *countedTerms) func() option_candidates_page.ATMFunc {
	t.Helper()
	a, _ := testApp(t, "OT_PG_DSN_PAGES=pages-dsn\n")
	a.profile.Name = "real"
	cc := closeCounter{new(atomic.Int32)}
	a.deps.openSeries = func(context.Context, string) (store.SeriesStore, error) { return cSeries{closeCounter: cc}, nil }
	a.deps.openOptionEod = func(context.Context, string) (store.OptionEodStore, error) { return cEod{closeCounter: cc}, nil }
	a.deps.openQuoteSnapshot = func(context.Context, string) (store.QuoteSnapshotStore, error) {
		return cQuotes{closeCounter: cc}, nil
	}
	a.deps.openOptionCatalog = func(context.Context, string) (store.OptionEodCatalogStore, error) {
		return cCatalog{closeCounter: cc}, nil
	}
	a.deps.openOptionTerms = func(context.Context, string) (store.OptionTermsStore, error) { return terms, nil }
	a.deps.openInstrumentName = func(context.Context, string) (store.InstrumentNameStore, error) {
		return cNames{closeCounter: cc}, nil
	}
	a.deps.openReadingView = func(context.Context, string) (store.ReadingViewReader, error) { return cView{closeCounter: cc}, nil }
	a.deps.openOptionDay = func(context.Context, string) (optionday.DayReader, error) { return days, nil }
	got := capturePage(a)
	rd, closeFn, err := openSiteReaders(t.Context(), a)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeFn)
	// The other readers of the page are the demo ones; the chain readers stay as opened.
	rd.series, rd.view, rd.names, rd.cands = demoReader{}, demoView{}, demoOption{}, demoCandidates{}
	h := siteHandler(a, candidatesClock, "2026-11-05", rd, echoHandler, http.NotFoundHandler())
	return func() option_candidates_page.ATMFunc {
		if rec := candidatesGet(t, h, http.MethodGet, "/"+siteCandidatesRoute); rec.Code != 200 {
			t.Fatalf("code %d %s", rec.Code, rec.Body.String())
		}
		return candidatesConfig(time.UTC, "r", "b", "candidates", *got).ATMFor
	}
}

func atm(t *testing.T, f option_candidates_page.ATMFunc, u int, day contracts.Day) {
	t.Helper()
	if _, _, err := f(t.Context(), u, day, "2026-12-18", "96.50"); err != nil {
		t.Fatal(err)
	}
}

func TestChainCacheSecondBuildReadsNothing(t *testing.T) {
	// covers: A1
	t.Parallel()
	days, terms := newMarkedDays(), &countedTerms{}
	build := chainSite(t, days, terms)
	f := build()
	atm(t, f, 1, cacheDay3)
	atm(t, f, 2, cacheDay3)
	before := terms.count()
	f = build()
	atm(t, f, 1, cacheDay3)
	atm(t, f, 2, cacheDay3)
	if days.read(1) != 1 || days.read(2) != 1 || terms.count() != before {
		t.Fatalf("chain reads %d %d, terms calls %d then %d", days.read(1), days.read(2), before, terms.count())
	}
}

func TestChainCacheRereadsOnlyChangedUnderlying(t *testing.T) {
	// covers: A2
	t.Parallel()
	days := newMarkedDays()
	build := chainSite(t, days, &countedTerms{})
	f := build()
	atm(t, f, 1, cacheDay3)
	atm(t, f, 2, cacheDay3)
	days.marks[2][cacheDay3] = "b"
	f = build()
	atm(t, f, 1, cacheDay3)
	atm(t, f, 2, cacheDay3)
	if days.read(1) != 1 || days.read(2) != 2 {
		t.Fatalf("chain reads %d %d, want 1 2", days.read(1), days.read(2))
	}
}

func TestChainCacheMarkErrorRereads(t *testing.T) {
	// covers: A3
	t.Parallel()
	days := newMarkedDays()
	build := chainSite(t, days, &countedTerms{})
	atm(t, build(), 1, cacheDay3)
	atm(t, build(), 1, cacheDay3)
	if days.read(1) != 1 {
		t.Fatalf("chain reads %d with an unchanged mark", days.read(1))
	}
	days.markErr = errors.New("boom")
	atm(t, build(), 1, cacheDay3)
	atm(t, build(), 1, cacheDay3)
	if days.read(1) != 3 {
		t.Fatalf("chain reads %d, want 3: a failed mark read must reread", days.read(1))
	}
}

func TestChainCacheErrorNotKept(t *testing.T) {
	// covers: A4
	t.Parallel()
	days := newMarkedDays()
	build := chainSite(t, days, &countedTerms{})
	days.readErr = errors.New("boom")
	if _, _, err := build()(t.Context(), 1, cacheDay3, "2026-12-18", "96.50"); err == nil {
		t.Fatal("want the read error")
	}
	days.readErr = nil
	atm(t, build(), 1, cacheDay3)
	atm(t, build(), 1, cacheDay3)
	if days.read(1) != 2 {
		t.Fatalf("chain reads %d, want 2: the failed one and one kept", days.read(1))
	}
}

func TestChainCacheConcurrentSingleRead(t *testing.T) {
	// covers: A5
	t.Parallel()
	days := newMarkedDays()
	build := chainSite(t, days, &countedTerms{})
	first, second := build(), build()
	synctest.Test(t, func(t *testing.T) {
		days.gate = make(chan struct{})
		var wg sync.WaitGroup
		for _, f := range []option_candidates_page.ATMFunc{first, second} {
			wg.Go(func() { atm(t, f, 1, cacheDay3) })
		}
		synctest.Wait()
		close(days.gate)
		wg.Wait()
	})
	if days.read(1) != 1 {
		t.Fatalf("chain reads %d, want 1", days.read(1))
	}
}

func TestSiteChainCacheSharedAcrossRequests(t *testing.T) {
	// covers: A6
	t.Parallel()
	days := newMarkedDays()
	build := chainSite(t, days, &countedTerms{})
	for range 3 {
		atm(t, build(), 1, cacheDay3)
	}
	if days.read(1) != 1 {
		t.Fatalf("chain reads %d over three requests, want 1", days.read(1))
	}
}

func TestChainCacheKeepsTwoDays(t *testing.T) {
	// covers: A7
	t.Parallel()
	days := newMarkedDays()
	build := chainSite(t, days, &countedTerms{})
	f := build()
	for _, d := range []contracts.Day{cacheDay1, cacheDay2, cacheDay3} {
		atm(t, f, 1, d)
	}
	f = build()
	atm(t, f, 1, cacheDay2)
	atm(t, f, 1, cacheDay3)
	if days.read(1) != 3 {
		t.Fatalf("chain reads %d, want 3: the two newest days are kept", days.read(1))
	}
	atm(t, f, 1, cacheDay1)
	if days.read(1) != 4 {
		t.Fatalf("chain reads %d, want 4: the oldest day is dropped", days.read(1))
	}
}
