package optionopen

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// vanishRig lists a group of stored contracts on day one; on day two the listing answers nothing and, when inChain
// is false, the chain no longer shows the group's expiry by the time the group is asked.
func vanishRig(t *testing.T, inChain bool) *recRig {
	t.Helper()
	g := newRecRig(t)
	g.say(both(7001, "100", "105", "110")...)
	require.NoError(t, errOf(g.runDay("2026-11-23", 22)))
	require.Empty(t, retiredStrikes(g))
	list := g.lst.list
	g.lst.list = func(n int, s string, e contracts.Day, class string) ([]broker.Contract, error) {
		if !inChain {
			g.offs["AAA"] = []int{40}
		}
		return list(n, s, e, class)
	}
	g.answer = nil
	return g
}

func TestVanishedClassGroupRetired(t *testing.T) { // covers: A4
	t.Parallel()
	g := vanishRig(t, false)
	g.runDay("2026-11-24", 21)
	require.Equal(t, map[string]bool{"100C": true, "100P": true, "105C": true, "105P": true, "110C": true, "110P": true}, retiredStrikes(g))
	require.Equal(t, "listed", g.group("AAA", 21).Outcome, "a vanished group is not a short run")
	refs, _ := g.opts.ListOptions(context.Background(), g.id("AAA"))
	require.Len(t, refs, 6, "nothing is deleted")
}

func TestEmptyGroupStillInChainNotRetired(t *testing.T) {
	t.Parallel()
	g := vanishRig(t, true)
	g.runDay("2026-11-24", 21)
	require.Empty(t, retiredStrikes(g))
	require.Equal(t, "short", g.group("AAA", 21).Outcome)
}
