package optionopen

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/store/openquote"
)

// setRefExchange rewrites the stored exchange and currency of every option of the stores.
func setRefExchange(s *pullStores, exchange, currency string) {
	for u, refs := range s.refs {
		for i := range refs {
			refs[i].Exchange, refs[i].Currency = exchange, currency
		}
		s.refs[u] = refs
	}
}

func askedOptions(b *fakeBroker) []broker.Contract {
	var out []broker.Contract
	for _, cs := range b.optCalls {
		out = append(out, cs...)
	}
	return out
}

func TestUsOptionQuoteRoutesSmartPull(t *testing.T) {
	t.Parallel()
	// covers: A1
	s := seed(1, 3)
	setRefExchange(s, "IBUSOPT", "USD")
	b := newFake(100)
	require.NoError(t, runAll(t, newPull(t, s, b)).Err)
	asked := askedOptions(b)
	require.NotEmpty(t, asked)
	for _, c := range asked {
		require.Equal(t, "SMART", c.Exchange)
		require.NotZero(t, c.ConID)
		require.Equal(t, "S1", c.TradingClass)
		require.Equal(t, "100", c.Multiplier)
	}
}

func TestUsOptionQuoteRoutesSmartGap(t *testing.T) {
	t.Parallel()
	// covers: A1
	s := gapStore(2, 60, 99, 89, 99)
	setRefExchange(s, "IBUSOPT", "USD")
	b := newFake(90)
	require.NoError(t, runAll(t, newPull(t, s, b)).Err)
	asked := askedOptions(b)
	require.NotEmpty(t, asked)
	for _, c := range asked {
		require.Equal(t, "SMART", c.Exchange)
	}
	require.True(t, askedIDs(b)[gapID(1, 85)], "a gap contract outside the plan was asked")
}

func TestNonUsOptionKeepsStoredExchange(t *testing.T) {
	t.Parallel()
	s := seed(1, 3)
	setRefExchange(s, "OSE.JPN", "JPY")
	b := newFake(100)
	require.NoError(t, runAll(t, newPull(t, s, b)).Err)
	asked := askedOptions(b)
	require.NotEmpty(t, asked)
	for _, c := range asked {
		require.Equal(t, "OSE.JPN", c.Exchange)
	}
}

func TestUsOptionResolveStoresSmart(t *testing.T) {
	t.Parallel()
	// covers: A3
	ch := oneChain()
	ch.Exchange = "IBUSOPT"
	r := newRig(ch)
	res := r.run(t, NewResolve, ResolveOptions{}, "AAPL")
	require.NoError(t, res.Err)
	require.NotEmpty(t, r.brk.asked)
	for _, c := range r.brk.asked {
		require.Equal(t, "SMART", c.Exchange)
	}
	var stored []openquote.OptionRef
	for _, refs := range r.opts.refs {
		stored = append(stored, refs...)
	}
	require.NotEmpty(t, stored)
	for _, ref := range stored {
		require.Equal(t, "SMART", ref.Exchange)
	}
}
