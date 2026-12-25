package optionopen

import (
	"context"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"
	"github.com/stretchr/testify/require"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// A key whose stocks all reach the share is present: the counts of the run stay within the missing rate of the job,
// with ask-only rows and one silent row, in the US and the JP pull.
func TestPullNoQuoteAndAskOnlyAreAnsweredKeyIsPresent(t *testing.T) { // covers: A3
	t.Parallel()
	for _, market := range []string{"US", "JP"} {
		t.Run(market, func(t *testing.T) {
			t.Parallel()
			s := putStore(1, 20)
			askOnly, q := sampleQuote(t, "2", "NULL", true), silent(t)
			b := newFake(100)
			if market == "JP" {
				for i := range s.refs[1] {
					s.refs[1][i].Expiry = "2027-01-10"
				}
				b.clk = clockwork.NewFakeClockAt(time.Date(2026, 11, 11, 0, 5, 0, 0, time.UTC))
			}
			script(b, func(id, _ int) *broker.Quote {
				switch {
				case id == 1000:
					return q
				case id < 1006:
					return &askOnly
				}
				return nil
			})
			build, deps := NewPull, PullDeps{Broker: b, Plans: s, Contracts: s, Writer: s, Instruments: s, Clock: b.clk}
			if market == "JP" {
				build, deps.Plans = NewPullJP, jpPlans{s}
			}
			j, err := build(deps)
			require.NoError(t, err)
			res := runAll(t, j)
			require.NoError(t, res.Err)
			require.Equal(t, 20, res.Returned)
			require.Equal(t, 19, res.Usable)
			rate, ok := j.(interface{ MissingRateMax() float64 })
			require.True(t, ok)
			require.LessOrEqual(t, float64(res.Returned-res.Usable), rate.MissingRateMax()*float64(res.Returned))
		})
	}
}

// runTwice runs the keys of the day twice over one reason writer and returns the scopes written by each run.
func runTwice(t *testing.T, s *pullStores, b *fakeBroker) (first, second []string) {
	t.Helper()
	w := &fakeReasons{}
	j, err := NewPull(PullDeps{Broker: b, Plans: s, Contracts: s, Writer: s, Instruments: s, Clock: b.clk, Reasons: w})
	require.NoError(t, err)
	keys, _, err := j.Plan(context.Background(), pullDay)
	require.NoError(t, err)
	scopes := func() []string {
		j.Run(context.Background(), pullDay, keys)
		var out []string
		for _, r := range w.of(pullDay, PullDatasetID, keys[0].SubjectKey) {
			out = append(out, r.Scope)
		}
		return out
	}
	return scopes(), scopes()
}

func TestPullRerunKeepsMissingContractNames(t *testing.T) {
	t.Parallel()
	s := putStore(2, 20)
	q := silent(t)
	b := newFake(100)
	script(b, func(id, _ int) *broker.Quote {
		if id >= 1000 && id < 1010 || id == 2000 {
			return q
		}
		return nil
	})
	first, second := runTwice(t, s, b)
	require.Len(t, first, 11)
	require.Contains(t, first, "contract:S2    261211P00095000")
	require.Equal(t, first, second)
}

func TestPullRerunKeepsBandHoles(t *testing.T) {
	t.Parallel()
	first, second := runTwice(t, holeStore(), newFake(90))
	require.Len(t, first, 1)
	require.Equal(t, first, second)
}

func TestPullRerunKeepsAddedRowsWithoutQuote(t *testing.T) {
	t.Parallel()
	b := newFake(90)
	noQuoteAdded(b)
	first, second := runTwice(t, gapStore(2, 60, 99, 89, 99), b)
	require.Len(t, first, 1)
	require.Equal(t, first, second)
}

// storeAnswered stores an ok row for every item but those of skip.
func storeAnswered(t *testing.T, s *pullStores, skip int) {
	t.Helper()
	var rows []contracts.OptionOpen
	for _, it := range s.items {
		if it.InstrumentID != skip {
			rows = append(rows, storedRow(sessDay, "0945", it.InstrumentID, stOK))
		}
	}
	require.NoError(t, s.InsertOptionOpen(context.Background(), rows))
}

func TestPullHeldContractWithAProblemIsNotSent(t *testing.T) {
	t.Parallel()
	s := putStore(1, 20)
	s.items[0].Class = "held"
	for i, in := range s.insts {
		if in.ID == 1000 {
			s.insts[i].Identifiers = []store.Identifier{}
		}
	}
	storeAnswered(t, s, 1000)
	r := storedRow(sessDay, "0945", 1000, stError)
	r.ErrorCode = new("NO_INSTRUMENT")
	require.NoError(t, s.InsertOptionOpen(context.Background(), []contracts.OptionOpen{r}))
	b := newFake(100)
	sc := script(b, func(int, int) *broker.Quote { return nil })
	require.NoError(t, runAll(t, newPull(t, s, b)).Err)
	require.Empty(t, sc.asks)
}

func TestPullHeldContractAskedOnceMoreWithoutStoredRow(t *testing.T) { // covers: A5
	t.Parallel()
	s := putStore(1, 20)
	s.items[0].Class = "held"
	storeAnswered(t, s, 1000)
	q := silent(t)
	b := newFake(100)
	sc := script(b, func(int, int) *broker.Quote { return q })
	require.NoError(t, runAll(t, newPull(t, s, b)).Err)
	wantAsks(t, s, sc, func(id int) int {
		if id == 1000 {
			return 2 // its first ask and the one more of an unanswered held contract
		}
		return 0
	})
}
