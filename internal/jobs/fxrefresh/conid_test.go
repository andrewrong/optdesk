package fxrefresh

import (
	"context"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/store"
)

// pairBook keeps ibkr_conid by "<type>:<name>" as master.instrument_identifier does.
type pairBook struct {
	mu       sync.Mutex
	ids      map[string]int64
	recorded []string
}

func (p *pairBook) ConID(_ context.Context, typ, name string) (int64, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	id, ok := p.ids[typ+":"+name]
	return id, ok, nil
}

func (p *pairBook) RecordConID(_ context.Context, spec store.InstrumentSpec, conID int64) (int64, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	k := spec.Type + ":" + spec.Name
	prev := p.ids[k]
	p.ids[k] = conID
	p.recorded = append(p.recorded, k+"="+strconv.FormatInt(conID, 10))
	return prev, nil
}

// bookedSlots is the intraday writer that also keeps the con ids.
type bookedSlots struct {
	*slotStore
	*pairBook
}

// countingBroker counts ResolveContract calls.
type countingBroker struct {
	*snapBroker
	mu sync.Mutex
	n  int
}

func (c *countingBroker) ResolveContract(ctx context.Context, k broker.Contract) (broker.Resolved, error) {
	c.mu.Lock()
	c.n++
	c.mu.Unlock()
	return c.snapBroker.ResolveContract(ctx, k)
}

// covers: A3
func TestFxIntradayConIDFromIdentifierTable(t *testing.T) {
	t.Parallel()
	t.Run("stored con id: the broker is not asked and the snapshot carries it", func(t *testing.T) {
		t.Parallel()
		br := &countingBroker{snapBroker: &snapBroker{bid: new(153.40), ask: new(153.44)}}
		w := bookedSlots{newSlotStore(), &pairBook{ids: map[string]int64{"fx:USD.JPY": 3001}}}
		j := newIntraday(t, br, w, &stepClock{t: time.Date(2026, 11, 9, 16, 0, 0, 0, time.UTC)})
		if res := runIntraday(t, j); res.Err != nil {
			t.Fatal(res.Err)
		}
		if br.n != 0 || len(br.asked) == 0 || br.asked[0][0].ConID != 3001 {
			t.Fatalf("resolve calls %d, asked %+v", br.n, br.asked)
		}
	})
	t.Run("missing con id: resolved and written back", func(t *testing.T) {
		t.Parallel()
		br := &countingBroker{snapBroker: &snapBroker{bid: new(153.40), ask: new(153.44)}}
		book := &pairBook{ids: map[string]int64{}}
		j := newIntraday(t, br, bookedSlots{newSlotStore(), book}, &stepClock{t: time.Date(2026, 11, 9, 16, 0, 0, 0, time.UTC)})
		if res := runIntraday(t, j); res.Err != nil {
			t.Fatal(res.Err)
		}
		want := "fx:USD.JPY=" + strconv.FormatInt(br.asked[0][0].ConID, 10)
		if len(book.recorded) != 1 || book.recorded[0] != want {
			t.Fatalf("recorded %v, want [%s]", book.recorded, want)
		}
	})
}

// bookedMem is the fx_refresh store that also keeps the con ids.
type bookedMem struct {
	*memFx
	*pairBook
}

// covers: A3
func TestFxRefreshConIDFromIdentifierTable(t *testing.T) {
	t.Parallel()
	b := &fakeBroker{listed: true}
	h := &fakeHistory{bars: []broker.Bar{mkbar("2026-11-09", "153.2150")}}
	// the stored id is the one the broker answers: the weekly recheck asks once and changes nothing
	book := &pairBook{ids: map[string]int64{"fx:USD.JPY": 9001}}
	j, err := New(b, h, bookedMem{&memFx{}, book}, &memFx{}, fixedClock{})
	if err != nil {
		t.Fatal(err)
	}
	if res := j.Run(context.Background(), runDay, usdjpy); res.Err != nil {
		t.Fatal(res.Err)
	}
	if len(b.resolved) != 1 || len(book.recorded) != 0 || len(h.queries) != 1 || h.queries[0].Contract.ConID != 9001 {
		t.Fatalf("resolved %d, queries %+v", len(b.resolved), h.queries)
	}
}
