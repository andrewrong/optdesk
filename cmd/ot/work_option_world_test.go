package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/contracts/gen"
	"github.com/andrewrong/optdesk/internal/jobs/optionopen"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/openquote"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// The world of the ledger's tests of the option jobs: the real option_open pull behind the real backfiller and
// reconciler over the harness of the account jobs, with a plan, a contract list, the stored rows and a broker that
// counts what it is asked. The session of 12-24 opens at 14:00 UTC, so the pull is due at 14:05 and its window
// closes at 15:30 (10:30 New York).

const (
	opDataset = "obs.option_open"
	opDay     = contracts.Day("2026-12-24")
)

var opOpen = time.Date(2026, 12, 24, 14, 5, 0, 0, time.UTC)

// How the broker answers one contract.
const (
	opQuoted = iota
	opNobody // answered: nobody quotes it
	opSilent // no field in time
	opBroken // the gateway is away for the call that holds it
)

type opStores struct {
	mu     sync.Mutex
	items  []contracts.OptionOpenItem
	refs   map[int64][]openquote.OptionRef
	insts  []store.Instrument
	stored map[string]contracts.OptionOpen
}

func (s *opStores) Plan(_ context.Context, day contracts.Day, slot string, _ ...int64) ([]contracts.OptionOpenItem, error) {
	if day != opDay || slot != "0945" {
		return nil, nil
	}
	return slices.Clone(s.items), nil
}

func (s *opStores) ListOptions(_ context.Context, u int64) ([]openquote.OptionRef, error) {
	return s.refs[u], nil
}

func (s *opStores) InsertOptionOpen(_ context.Context, rows []contracts.OptionOpen) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range rows {
		s.stored[r.SessionDay.Format(time.DateOnly)+"|"+r.Slot+"|"+strconv.Itoa(r.InstrumentID)] = r
	}
	return nil
}

func (s *opStores) OptionOpenSlot(_ context.Context, day contracts.Day, slot string, ids []int64,
) ([]contracts.OptionOpen, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []contracts.OptionOpen
	for _, id := range ids {
		if r, ok := s.stored[string(day)+"|"+slot+"|"+strconv.FormatInt(id, 10)]; ok {
			out = append(out, r)
		}
	}
	return out, nil
}

func (s *opStores) Instruments(_ context.Context, ids []int64) ([]store.Instrument, error) {
	var out []store.Instrument
	for _, in := range s.insts {
		if slices.Contains(ids, in.ID) {
			out = append(out, in)
		}
	}
	return out, nil
}

// opBroker answers the options by instrument id (its con id over ten) and counts how often each was asked.
type opBroker struct {
	broker.Broker
	now   func() time.Time
	mu    sync.Mutex
	how   map[int]int
	asked map[int]int
}

func (b *opBroker) Snapshot(_ context.Context, _ broker.Kind, cs []broker.Contract) ([]broker.Quote, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]broker.Quote, len(cs))
	var failed error
	for i, c := range cs {
		price := 100.0
		q := broker.Quote{Contract: c, Status: broker.StatusOK, MarketDataType: 1, ReceivedAt: b.now(), Last: &price}
		if c.SecType != "OPT" {
			out[i] = q
			continue
		}
		id := int(c.ConID / 10)
		b.asked[id]++
		bid, ask, iv := 1.0, 2.0, 0.3
		q.Last = nil
		switch b.how[id] {
		case opQuoted:
			q.Bid, q.Ask, q.ImpliedVol = &bid, &ask, &iv
		case opNobody:
			q.Status = broker.StatusPartial
			q.Missing = []broker.MissingField{{Field: "bid", Reason: broker.MissingInvalid},
				{Field: "ask", Reason: broker.MissingInvalid}}
		case opSilent:
			q.Status = broker.StatusNoData
		case opBroken:
			failed = pubDown{} // the gateway is away: the call counts no contract as asked
		}
		out[i] = q
	}
	return out, failed
}

// set makes the broker answer the contracts of ids as how.
func (b *opBroker) set(how int, ids ...int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, id := range ids {
		b.how[id] = how
	}
}

func (b *opBroker) times(id int) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.asked[id]
}

func (b *opBroker) calls() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := 0
	for _, v := range b.asked {
		n += v
	}
	return n
}

type opWorld struct {
	*adWorld
	stores *opStores
	broker *opBroker
	ids    map[string][]int // contracts by stock
}

// opStock is a stock with a number of planned contracts.
type opStock struct {
	name string
	n    int
}

// newOP is a world at the slot of the pull with a plan of the stocks, in their order.
func newOP(stocks ...opStock) *opWorld {
	w := &opWorld{adWorld: newAD(opOpen), ids: map[string][]int{},
		stores: &opStores{refs: map[int64][]openquote.OptionRef{}, stored: map[string]contracts.OptionOpen{}}}
	w.broker = &opBroker{now: w.clk.Now, how: map[int]int{}, asked: map[int]int{}}
	session, _ := time.Parse(time.DateOnly, string(opDay))
	conid := func(id int64) []store.Identifier {
		return []store.Identifier{{Scheme: "ibkr_conid", Value: strconv.FormatInt(id*10, 10)}}
	}
	s := w.stores
	for i, st := range stocks {
		u := int64(i + 1)
		s.insts = append(s.insts, store.Instrument{ID: u, Identifiers: conid(u),
			Spec: store.InstrumentSpec{Type: "stock", Name: st.name, Currency: "USD"}})
		for k := range st.n {
			id := u*1000 + int64(k)
			w.ids[st.name] = append(w.ids[st.name], int(id))
			s.insts = append(s.insts, store.Instrument{ID: id, Identifiers: conid(id)})
			s.refs[u] = append(s.refs[u], openquote.OptionRef{UnderlyingID: u, Currency: "USD", Exchange: "SMART",
				TradingClass: st.name, Multiplier: "100", Expiry: "2027-01-15", Strike: strconv.Itoa(99 - k), Right: "P",
				InstrumentID: id})
			s.items = append(s.items, contracts.OptionOpenItem{SessionDay: types.SerializableDate{Time: session},
				Slot: "0945", PlanID: "6ba7b811-9dad-11d1-80b4-00c04fd430c8", InstrumentID: int(id), UnderlyingID: int(u),
				Class: gen.OptionOpenItemClassHeld, Rank: k + 1, PlannedSpot: 100, Sigma: 0.3,
				SigmaSource: gen.OptionOpenItemSigmaSourcePriorClose})
		}
	}
	w.make = func(t *testing.T) []contracts.Job {
		t.Helper()
		j, err := optionopen.NewPull(optionopen.PullDeps{Broker: w.broker, Plans: s, Contracts: s, Writer: s,
			Instruments: s, Clock: w.clk})
		if err != nil {
			t.Fatal(err)
		}
		return []contracts.Job{j}
	}
	return w
}

// minutes advances the clock in steps of five minutes, with the console turns after each.
func (w *opWorld) minutes(t *testing.T, n int) {
	t.Helper()
	for range n / 5 {
		w.clk.Advance(5 * time.Minute)
		w.turn(t)
	}
}

func (w *opWorld) stock(name string) workitem.Item { return w.item(opDataset, name, opDay) }

// opSample reads the captured runs of the option datasets of 12-24: the number of contracts stored of each stock
// (usable_n of the gap pass).
func opSample(t *testing.T) []opStock {
	t.Helper()
	var out []opStock
	for line := range strings.SplitSeq(strings.TrimSpace(string(readTestdata(t, "option_runs_1224.txt"))), "\n") {
		f := strings.Split(line, "\t")
		if f[0] != "master.option_contract.gap" || slices.ContainsFunc(out, func(s opStock) bool { return s.name == f[1] }) {
			continue
		}
		n, err := strconv.Atoi(f[6])
		if err != nil {
			t.Fatalf("usable_n of %q: %v", line, err)
		}
		out = append(out, opStock{f[1], n})
	}
	return out
}

func readTestdata(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}
