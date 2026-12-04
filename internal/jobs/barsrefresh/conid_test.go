package barsrefresh

import (
	"bytes"
	"context"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/store"
)

// conBook is a resolver that also keeps the ibkr_conid of a named instrument, as master.instrument_identifier does.
type conBook struct {
	fakeResolver
	mu       sync.Mutex
	ids      map[string]int64 // "<type>:<name>" -> con id
	recorded []string         // "<type>:<name>=<con id>", one per RecordConID call
}

func (c *conBook) ConID(_ context.Context, typ, name string) (int64, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	id, ok := c.ids[typ+":"+name]
	return id, ok, nil
}

func (c *conBook) RecordConID(_ context.Context, spec store.InstrumentSpec, conID int64) (int64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	k := spec.Type + ":" + spec.Name
	prev := c.ids[k]
	c.ids[k] = conID
	c.recorded = append(c.recorded, k+"="+itoa(conID))
	return prev, nil
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// fixedBroker answers every ResolveContract with one con id.
type fixedBroker struct {
	broker.Broker
	id int64
	n  int
}

func (f *fixedBroker) ResolveContract(_ context.Context, c broker.Contract) (broker.Resolved, error) {
	f.n++
	c.ConID = f.id
	return broker.Resolved{Listed: true, Contract: c}, nil
}

func indexJob(t *testing.T, b broker.Broker, book *conBook, h *fakeHistory) *job {
	t.Helper()
	j, err := newJob(b, h, book, &memBars{}, &memBars{}, nil, fixedClock{})
	if err != nil {
		t.Fatal(err)
	}
	j.(*job).m.AdjustedCadenceDays = 0
	return j.(*job)
}

// covers: A3
func TestConIDFromIdentifierTable(t *testing.T) {
	t.Parallel()
	t.Run("stored con id is used and the broker is not asked", func(t *testing.T) {
		t.Parallel()
		book := &conBook{ids: map[string]int64{"index:SPX": 4001}}
		h := &fakeHistory{answer: fixed(mkbar("2026-11-09", "10"))}
		b := &fixedBroker{id: 9999}
		j := indexJob(t, b, book, h)
		if res := j.Run(context.Background(), runDay, keysOf("index:SPX")); res.Err != nil {
			t.Fatal(res.Err)
		}
		if b.n != 0 || len(h.queries) == 0 || h.queries[0].Contract.ConID != 4001 {
			t.Fatalf("resolve calls %d, queries %+v", b.n, h.queries)
		}
	})
	t.Run("missing con id is resolved once and written back", func(t *testing.T) {
		t.Parallel()
		book := &conBook{ids: map[string]int64{}}
		h := &fakeHistory{answer: fixed(mkbar("2026-11-09", "10"))}
		b := &fixedBroker{id: 5005}
		j := indexJob(t, b, book, h)
		for range 2 {
			if res := j.Run(context.Background(), runDay, keysOf("index:SPX")); res.Err != nil {
				t.Fatal(res.Err)
			}
		}
		if len(book.recorded) != 1 || book.recorded[0] != "index:SPX=5005" || b.n != 1 {
			t.Fatalf("recorded %v, resolve calls %d", book.recorded, b.n)
		}
	})
}

// covers: A4
func TestWeeklyConIDRecheck(t *testing.T) {
	t.Parallel()
	run := func(t *testing.T, brokerID int64) (*conBook, string) {
		t.Helper()
		book := &conBook{ids: map[string]int64{"index:SPX": 4001}}
		h := &fakeHistory{answer: fixed(mkbar("2026-11-09", "10"))}
		j := indexJob(t, &fixedBroker{id: brokerID}, book, h)
		j.m.AdjustedCadenceDays = 7 // the weekly step is due: no adjusted_last row is stored
		var buf bytes.Buffer
		j.log = slog.New(slog.NewTextHandler(&buf, nil))
		if res := j.Run(context.Background(), runDay, keysOf("index:SPX")); res.Err != nil {
			t.Fatal(res.Err)
		}
		return book, buf.String()
	}
	t.Run("different id: one WARN and an update", func(t *testing.T) {
		t.Parallel()
		book, logs := run(t, 4002)
		if n := strings.Count(logs, "level=WARN"); n != 1 {
			t.Errorf("WARN lines = %d in %q", n, logs)
		}
		if len(book.recorded) != 1 || book.recorded[0] != "index:SPX=4002" {
			t.Errorf("recorded %v", book.recorded)
		}
	})
	t.Run("same id: no log and no write", func(t *testing.T) {
		t.Parallel()
		book, logs := run(t, 4001)
		if strings.Contains(logs, "level=WARN") || len(book.recorded) != 0 {
			t.Errorf("logs %q recorded %v", logs, book.recorded)
		}
	})
}
