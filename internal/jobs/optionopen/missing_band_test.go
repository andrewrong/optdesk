package optionopen

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/openquote"
)

// holeID is the instrument id of the call that lists the strike 85 of the first expiry of stock 1.
const holeID = 9001

// holeStore is gapStore with the put of strike 85 on the first expiry not stored: a call is stored at that strike, so
// the expiry lists the strike, and the band (a spot of 90) needs a put there.
func holeStore() *pullStores {
	s := gapStore(3, 60, 99, 89, 99)
	kept := s.refs[1][:0]
	for _, r := range s.refs[1] {
		if r.Expiry == contracts.Day(gapExpiries[0]) && r.Strike == "85" {
			continue
		}
		kept = append(kept, r)
	}
	s.refs[1] = append(kept, openquote.OptionRef{UnderlyingID: 1, Currency: "USD", Exchange: "SMART", TradingClass: "S1",
		Multiplier: "100", Expiry: contracts.Day(gapExpiries[0]), Strike: "85", Right: "C", InstrumentID: holeID})
	s.insts = append(s.insts, store.Instrument{ID: holeID, Identifiers: []store.Identifier{conidOf(holeID)}})
	return s
}

type missingRig struct {
	res     contracts.JobResult
	reasons *fakeReasons
	log     *bytes.Buffer
	keys    []contracts.ExpectedKey
}

func runMissing(t *testing.T, s *pullStores, b *fakeBroker) *missingRig {
	t.Helper()
	g := &missingRig{reasons: &fakeReasons{}, log: &bytes.Buffer{}}
	j, err := NewPull(PullDeps{Broker: b, Plans: s, Contracts: s, Writer: s, Instruments: s, Clock: b.clk, Reasons: g.reasons,
		Log: slog.New(slog.NewTextHandler(g.log, nil))})
	require.NoError(t, err)
	g.keys, _, err = j.Plan(context.Background(), pullDay)
	require.NoError(t, err)
	g.res = j.Run(context.Background(), pullDay, g.keys)
	return g
}

func (g *missingRig) missing() []string {
	var out []string
	for _, r := range g.reasons.of(pullDay, PullDatasetID, g.keys[0].SubjectKey) {
		if r.Code == codeMissingContract {
			out = append(out, r.Scope)
		}
	}
	return out
}

// noQuoteAdded answers no data for the added put of strike 85 on the second expiry (instrument 1185) and ok for the rest.
func noQuoteAdded(b *fakeBroker) {
	b.opt = func(_ int, cs []broker.Contract) ([]broker.Quote, error) {
		qs := okQuotes(b.clk, cs)
		for i, c := range cs {
			if c.ConID == int64(gapID(1, 85)*10) {
				qs[i] = broker.Quote{Contract: c, Status: broker.StatusNoData, ReceivedAt: b.clk.Now()}
			}
		}
		return qs, nil
	}
}

func warnLines(g *missingRig, sub string) []string {
	var out []string
	for l := range strings.SplitSeq(g.log.String(), "\n") {
		if strings.Contains(l, "level=WARN") && strings.Contains(l, sub) {
			out = append(out, l)
		}
	}
	return out
}

func TestBandStrikeWithoutContractCountedMissing(t *testing.T) {
	t.Parallel()
	// covers: A1
	g := runMissing(t, holeStore(), newFake(90))
	require.NoError(t, g.res.Err)
	got := g.missing()
	require.Len(t, got, 1, "the put of strike 85 on the first expiry is in the band and has no stored contract")
	require.Contains(t, got[0], "85")
	require.Contains(t, got[0], gapExpiries[0])
}

func TestAddedBandRowWithoutQuoteCountedMissing(t *testing.T) {
	t.Parallel()
	// covers: A2
	b := newFake(90)
	noQuoteAdded(b)
	g := runMissing(t, gapStore(2, 60, 99, 89, 99), b)
	require.NoError(t, g.res.Err)
	got := g.missing()
	require.Len(t, got, 1, "the added put of strike 85 got no quote")
	require.Contains(t, got[0], "1185")
}

func TestMissingRateAndGapNoticeSeeNoContractStrikes(t *testing.T) {
	t.Parallel()
	// covers: A3
	g := runMissing(t, holeStore(), newFake(90))
	require.NoError(t, g.res.Err)
	// The missing-rate decision and the gap notice read the expected and the collected counts of the run and the
	// reason rows: the strike without a contract (hole) is one missing contract.
	require.Equal(t, 1, g.res.Returned-g.res.Usable, "the strike without a contract is one missing contract of the run")
	require.Len(t, g.missing(), 1)
}

func TestMissingWarnLinePerUnderlying(t *testing.T) {
	t.Parallel()
	// covers: A4
	b := newFake(90)
	noQuoteAdded(b)
	g := runMissing(t, holeStore(), b)
	require.NoError(t, g.res.Err)
	lines := warnLines(g, "no_contract=")
	require.Len(t, lines, 1, "one WARN line for stock 1: %s", g.log.String())
	require.Contains(t, lines[0], "no_contract=1")
	require.Contains(t, lines[0], "added_no_quote=1")
}

func TestNoMissingWhenBandFullyCovered(t *testing.T) {
	t.Parallel()
	// No-Red: the behaviour (nothing missing, no line) holds before the change; the test protects it.
	g := runMissing(t, gapStore(2, 60, 99, 89, 99), newFake(90))
	require.NoError(t, g.res.Err)
	require.Empty(t, g.missing())
	require.Equal(t, g.res.Returned, g.res.Usable)
	require.Empty(t, warnLines(g, "missing"))
}
