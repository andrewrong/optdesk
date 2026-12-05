package optionopen

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"sort"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// gapListBroker lists, per expiry, the puts of the strikes 78 to 84 (the strikes the stored chain of gapStore lacks
// below 85), or fails with err.
type gapListBroker struct {
	*fakeBroker
	mu   sync.Mutex
	reqs []listReq
	err  error
}

func (b *gapListBroker) ListContracts(_ context.Context, u broker.Contract, e contracts.Day, right, class string) ([]broker.Contract, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reqs = append(b.reqs, listReq{u: u, expiry: e, right: right, class: class})
	if b.err != nil {
		return nil, b.err
	}
	if right != "P" {
		return nil, nil
	}
	var out []broker.Contract
	idx := int64(sort.SearchStrings(gapExpiries, string(e)) + 1)
	for k := 78; k <= 84; k++ {
		out = append(out, broker.Contract{SecType: "OPT", Symbol: "S1", Expiry: string(e), Right: "P", Strike: strconv.Itoa(k),
			Multiplier: "100", TradingClass: "S1", Exchange: "SMART", Currency: "USD", ConID: idx*10000 + int64(k)})
	}
	return out, nil
}

// gapRelistRig is a pull of stock 1 whose stored puts reach down to lowest on three expiries, at a spot of 90.
type gapRelistRig struct {
	s      *fillStores
	b      *gapListBroker
	log    *bytes.Buffer
	pauses []time.Duration
}

func newGapRelistRig(t *testing.T, lowest int, listErr error) (*gapRelistRig, contracts.JobResult) {
	t.Helper()
	g := &gapRelistRig{s: &fillStores{pullStores: gapStore(3, lowest, 99, 89, 99)}, log: &bytes.Buffer{},
		b: &gapListBroker{fakeBroker: newFake(90), err: listErr}}
	j, err := NewPull(PullDeps{Broker: g.b, Plans: g.s, Contracts: g.s, Writer: g.s, Instruments: g.s, Clock: g.b.clk,
		Resolver: g.s, Options: g.s, Log: slog.New(slog.NewTextHandler(g.log, nil)),
		Pause: func(_ context.Context, d time.Duration) error { g.pauses = append(g.pauses, d); return nil }})
	require.NoError(t, err)
	return g, runAll(t, j)
}

func (g *gapRelistRig) askedConIDs() map[int64]bool {
	out := map[int64]bool{}
	for _, cs := range g.b.optCalls {
		for _, c := range cs {
			out[c.ConID] = true
		}
	}
	return out
}

func TestOpenGapRelistsMissingSide(t *testing.T) {
	t.Parallel()
	// covers: A1
	g, res := newGapRelistRig(t, 85, nil) // the open band at a spot of 90 reaches about 79.8; the store ends at 85
	require.NoError(t, res.Err)
	var got []string
	for _, r := range g.b.reqs {
		require.Equal(t, "P", r.right, "only the put side is missing: the call side is not listed")
		require.Equal(t, "S1", r.class)
		got = append(got, string(r.expiry))
	}
	sort.Strings(got)
	require.Equal(t, gapExpiries, got, "one request per expiry whose band is not covered")
}

func TestOpenGapRelistUsesPerSideQueryAndBackoff(t *testing.T) {
	t.Parallel()
	// covers: A2
	g, res := newGapRelistRig(t, 85, context.DeadlineExceeded)
	require.NoError(t, res.Err)
	require.Len(t, g.b.reqs, 2, "two timeouts in a row stop the relist, as in the pre-open listing")
	for _, r := range g.b.reqs {
		require.Contains(t, []string{"C", "P"}, r.right, "one side per call, never both")
	}
	require.Equal(t, []time.Duration{listPause, listPause}, g.pauses, "each timeout is followed by the 30 s wait")
}

func TestOpenGapRelistContractsCapturedSameDay(t *testing.T) {
	t.Parallel()
	// covers: A3
	g, res := newGapRelistRig(t, 85, nil)
	require.NoError(t, res.Err)
	// The band floors at a spot of 90 are 81.0, 79.8 and 78.7 on the three expiries: 4, 5 and 6 new in-band puts.
	require.Len(t, g.s.puts, 15, "the new in-band puts of each expiry are stored")
	asked := g.askedConIDs()
	for e, lowest := range []int{81, 80, 79} {
		for k := lowest; k <= 84; k++ {
			require.True(t, asked[int64(e+1)*10000+int64(k)], "new put %d of expiry %d is captured in the same run", k, e)
		}
		require.False(t, asked[int64(e+1)*10000+int64(lowest-1)], "a put below the band is not captured")
	}
	var added int
	for _, r := range g.s.stored {
		if r.InstrumentID >= 5000 && r.Status == stOK && !r.OutsideBand {
			added++
		}
	}
	require.Equal(t, 15, added, "each new contract has an ok capture row")
}

func TestOpenGapNoRelistWhenBandCovered(t *testing.T) {
	t.Parallel()
	// covers: A4
	g, res := newGapRelistRig(t, 60, nil)
	require.NoError(t, res.Err)
	require.Empty(t, g.b.reqs, "the stored puts reach below the band: no listing call")
}

func TestOpenGapRelistFailureKeepsExistingCapture(t *testing.T) {
	t.Parallel()
	// covers: A5
	g, res := newGapRelistRig(t, 85, errors.New("pacing violation"))
	require.NoError(t, res.Err, "a failed relist does not abort the open capture")
	require.True(t, g.askedConIDs()[int64(gapID(1, 88)*10)], "stored contracts of the band are still captured")
	require.Contains(t, g.log.String(), "open gap relist incomplete")
	require.Contains(t, g.log.String(), "S1")
}
