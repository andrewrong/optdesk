package optionopen

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/andrewrong/optdesk/internal/store"
)

// shifted is the COST case in small: conid 7001 was the 100 call and IBKR now lists it as the 95 call.
func (g *recRig) shiftedDay() {
	g.say(both(7001, "100", "105")...)
	require.NoError(g.t, errOf(g.runDay("2026-11-23", 22)))
	g.seedTerms()
	g.say(conTerm{7001, "C", "95"}, conTerm{7002, "P", "100"}, conTerm{7003, "C", "105"}, conTerm{7004, "P", "105"})
}

func TestListingRevisesTermsByConid(t *testing.T) { // covers: A2
	t.Parallel()
	g := newRecRig(t)
	g.shiftedDay()
	old := g.ref("100", "C")
	require.NoError(t, errOf(g.runDay("2026-11-24", 21)))

	require.Equal(t, 1, g.book.groups, "all changes of the group go to the store in one call")
	require.Len(t, g.book.revisions, 1)
	r := g.book.revisions[0]
	require.Equal(t, old.InstrumentID, r.InstrumentID, "found by the conid, not by the old strike")
	require.Equal(t, "95", r.Strike)
	require.Equal(t, "C", r.Right)
	require.Equal(t, g.exp(21), r.Expiry)
	require.Equal(t, "AAA   261215C00095000", r.OSI, "the osi of the new terms")
	require.Equal(t, "95", g.book.cur[old.InstrumentID].Strike)
}

func TestTermsChangeOutsideBandStillRevised(t *testing.T) { // covers: A2
	t.Parallel()
	g := newRecRig(t)
	g.say(both(7001, "100", "105", "110", "115", "120")...)
	require.NoError(t, errOf(g.runDay("2026-11-23", 22)))
	g.seedTerms()
	// a stored contract far outside the band of spot 100, bound to conid 7099
	g.book.cur[900] = store.OptionTerms{InstrumentID: 900, Right: "C", Strike: "300", Multiplier: "100", ExpirationDate: "2026-12-15"}
	g.ins.mu.Lock()
	g.ins.ids["ibkr_conid:7099"] = 900
	g.ins.mu.Unlock()
	g.say(append(both(7001, "100", "105", "110", "115", "120"), conTerm{7099, "C", "250"})...)
	require.NoError(t, errOf(g.runDay("2026-11-24", 21)))

	require.Len(t, g.book.revisions, 1)
	require.Equal(t, int64(900), g.book.revisions[0].InstrumentID)
	require.Equal(t, "250", g.book.revisions[0].Strike, "the band limits new contracts only")
}

func TestUnchangedTermsWriteNothing(t *testing.T) {
	t.Parallel()
	g := newRecRig(t)
	g.say(both(7001, "100", "105")...)
	require.NoError(t, errOf(g.runDay("2026-11-23", 22)))
	g.seedTerms()
	g.logs = nil
	require.NoError(t, errOf(g.runDay("2026-11-24", 21)))

	require.Zero(t, g.book.groups, "no change, no write")
	require.Empty(t, g.book.revisions)
	for _, l := range g.logs {
		require.NotContains(t, l, "terms changed")
	}
}

func TestTermsChangeLoggedForAnySymbolDeletesNothing(t *testing.T) { // covers: A6
	t.Parallel()
	g := newRecRig(t)
	g.shiftedDay()
	before, err := g.opts.ListOptions(t.Context(), g.id("AAA"))
	require.NoError(t, err)
	g.logs = nil
	require.NoError(t, errOf(g.runDay("2026-11-24", 21)))

	var warns, sums []string
	for _, l := range g.logs {
		switch {
		case strings.Contains(l, "terms changed summary"):
			sums = append(sums, l)
		case strings.Contains(l, "terms changed"):
			warns = append(warns, l)
		}
	}
	require.Len(t, warns, 1, "one line per change: %v", g.logs)
	for _, want := range []string{"warn:", "stage=", "symbol=AAA", "conid=7001", "old_strike=100", "new_strike=95", "right=C",
		"expiry=2026-12-15", "new_multiplier=100", "class=AAA"} {
		require.Contains(t, warns[0], want)
	}
	require.Len(t, sums, 1, "one summary line")
	require.Contains(t, sums[0], "changed=1")
	after, err := g.opts.ListOptions(t.Context(), g.id("AAA"))
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(after), len(before), "nothing is deleted")
	require.Len(t, g.book.versions, 1, "the old version is kept as a closed one")
}

func TestStoppedRunGroupsAskedFirstNextDay(t *testing.T) { // covers: A7
	t.Parallel()
	g := newLRig(t, "AAA")
	g.lst.dur = 30 * time.Second
	g.setDay("2026-11-23")
	g.offs["AAA"] = []int{22, 29, 36}
	stopped := g.job(replaceKey(t, "list_budget_minutes = 45", "list_budget_minutes = 1"))
	require.NoError(t, errOf(g.run(stopped)))
	require.Equal(t, []string{"list:AAA@2026-12-15"}, g.lst.only("list:"), "the budget ends the run after the nearest group")

	g.lst.reset()
	g.lst.dur = 5 * time.Second
	g.setDay("2026-11-24")
	g.offs["AAA"] = []int{21, 28, 35}
	require.NoError(t, errOf(g.run(g.job(nil))))
	require.Equal(t, []string{"list:AAA@2026-12-22", "list:AAA@2026-12-29", "list:AAA@2026-12-15"}, g.lst.only("list:"),
		"the groups the stopped run did not ask come first, the group asked on the day before last")
}
