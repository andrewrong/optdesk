package optionopen

import (
	"context"
	"strconv"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/openquote"
)

// fillBroker is the pull's fake broker that also lists the contracts of one expiry, class and side.
type fillBroker struct {
	*fakeBroker
	mu     sync.Mutex
	reqs   []listReq
	answer []broker.Contract
}

func (b *fillBroker) ListContracts(_ context.Context, u broker.Contract, e contracts.Day, right, class string) ([]broker.Contract, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reqs = append(b.reqs, listReq{u: u, expiry: e, right: right, class: class})
	return b.answer, nil
}

// fillStores adds the write ports of the fill to pullStores.
type fillStores struct {
	*pullStores
	mu   sync.Mutex
	ids  map[string]int64
	puts []openquote.OptionRef
}

func (s *fillStores) ResolveInstrument(_ context.Context, key store.Identifier, _ store.InstrumentSpec, _ []store.Identifier) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ids == nil {
		s.ids = map[string]int64{}
	}
	k := key.Scheme + ":" + key.Value
	if _, ok := s.ids[k]; !ok {
		s.ids[k] = int64(5000 + len(s.ids))
	}
	return s.ids[k], nil
}

func (s *fillStores) PutOption(_ context.Context, r openquote.OptionRef) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.puts = append(s.puts, r)
	return nil
}

// noConID drops the con id of the option instruments of s.
func noConID(s *pullStores) {
	for i := range s.insts {
		if s.insts[i].ID >= 1000 {
			s.insts[i].Identifiers = nil
		}
	}
}

func newFillPull(t *testing.T, s *fillStores, b *fillBroker) contracts.Job {
	t.Helper()
	j, err := NewPull(PullDeps{Broker: b, Plans: s, Contracts: s, Writer: s, Instruments: s, Clock: b.clk,
		Resolver: s, Options: s})
	require.NoError(t, err)
	return j
}

func answerOf(strikes ...int) []broker.Contract {
	var out []broker.Contract
	for _, k := range strikes {
		out = append(out, broker.Contract{SecType: "OPT", Symbol: "S1", Expiry: "20261211", Right: "P", Strike: strconv.Itoa(k),
			Multiplier: "100", TradingClass: "S1", Exchange: "SMART", Currency: "USD", ConID: int64(7000 + k)})
	}
	return out
}

func TestOpenFillsMissingConidWithOneBatch(t *testing.T) {
	t.Parallel()
	// covers: A3
	ps := seed(1, 2)
	noConID(ps)
	s := &fillStores{pullStores: ps}
	b := &fillBroker{fakeBroker: newFake(100), answer: answerOf(95, 94)}
	res := runAll(t, newFillPull(t, s, b))
	require.NoError(t, res.Err)
	require.Len(t, b.reqs, 1, "both contracts are in one group: one batch request")
	q := b.reqs[0]
	require.Equal(t, "S1", q.u.Symbol)
	require.Equal(t, contracts.Day("2026-12-11"), q.expiry)
	require.Equal(t, "P", q.right)
	require.Equal(t, "S1", q.class)
	var asked []int64
	for _, call := range b.optCalls {
		for _, c := range call {
			asked = append(asked, c.ConID)
		}
	}
	require.ElementsMatch(t, []int64{7095, 7094}, asked, "the contracts are pulled under the con ids of the answer")
	require.Len(t, s.puts, 2, "the answered contracts are stored")
}

func TestOpenStillRecordsNoInstrumentOnceAfterBatch(t *testing.T) {
	t.Parallel()
	// covers: A4
	ps := seed(1, 2)
	noConID(ps)
	s := &fillStores{pullStores: ps}
	b := &fillBroker{fakeBroker: newFake(100), answer: answerOf(95)} // 94 is not in the answer
	runAll(t, newFillPull(t, s, b))
	require.Len(t, b.reqs, 1, "the group is requested once, whatever the number of contracts missing from it")
	codes := map[int]string{}
	for _, r := range ps.stored {
		if r.ErrorCode != nil {
			codes[r.InstrumentID] = *r.ErrorCode
		}
	}
	require.Equal(t, map[int]string{1001: "NO_INSTRUMENT"}, codes, "only the contract the answer lacks is NO_INSTRUMENT")
}
