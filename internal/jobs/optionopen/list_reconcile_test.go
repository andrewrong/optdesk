package optionopen

import (
	"context"
	"math/big"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/openquote"
)

// termsBook is the fake of the terms of the instruments: it reads the current version and revises it as the store
// does (the old version is closed, a new one is current, the exclusion is kept).
type termsBook struct {
	mu        sync.Mutex
	cur       map[int64]store.OptionTerms
	versions  []store.OptionTerms // closed versions, oldest first
	revisions []openquote.OptionTermsRevision
	groups    int                       // ReviseGroupTerms calls
	conids    func(int64) (int64, bool) // the instrument bound to a conid
}

func (b *termsBook) OptionTerms(_ context.Context, ids []int64) ([]store.OptionTerms, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []store.OptionTerms
	for _, id := range ids {
		if t, ok := b.cur[id]; ok {
			out = append(out, t)
		}
	}
	return out, nil
}

func sameNumber(a, b string) bool {
	x, ok1 := new(big.Rat).SetString(a)
	y, ok2 := new(big.Rat).SetString(b)
	return ok1 && ok2 && x.Cmp(y) == 0
}

func (b *termsBook) ReviseOptionTerms(_ context.Context, r openquote.OptionTermsRevision) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	t, ok := b.cur[r.InstrumentID]
	if !ok || (sameNumber(t.Strike, r.Strike) && sameNumber(t.Multiplier, r.Multiplier)) {
		return false, nil
	}
	b.versions = append(b.versions, t)
	t.Strike, t.Multiplier = r.Strike, r.Multiplier
	b.cur[r.InstrumentID] = t
	b.revisions = append(b.revisions, r)
	return true, nil
}

// retirements is an OptionRetireStore over dedupOptions.
type retirements struct{ opts *dedupOptions }

func (r retirements) SetRetired(_ context.Context, refs []openquote.OptionRef, retired bool) error {
	r.opts.mu.Lock()
	defer r.opts.mu.Unlock()
	for _, x := range refs {
		k := refKey(x.Expiry, x.Strike, x.Right, x.TradingClass)
		if cur, ok := r.opts.refs[x.UnderlyingID][k]; ok {
			cur.Retired = retired
			r.opts.refs[x.UnderlyingID][k] = cur
		}
	}
	return nil
}

// recRig is a list rig of the name AAA with one expiry, the terms book and the listing store, a one-day freshness
// and a listing the test sets per day.
type recRig struct {
	*lrig
	book    *termsBook
	listing *fakeListing
	answer  []broker.Contract
}

// conTerm is one contract of a scripted answer.
type conTerm struct {
	conID  int64
	right  string
	strike string
}

func newRecRig(t *testing.T) *recRig {
	t.Helper()
	g := &recRig{lrig: newLRig(t, "AAA"), book: &termsBook{cur: map[int64]store.OptionTerms{}}, listing: &fakeListing{}}
	g.offs["AAA"] = []int{22}
	g.book.conids = func(c int64) (int64, bool) { return g.ins.idOf("ibkr_conid:" + strconv.FormatInt(c, 10)) }
	g.tweak = func(d *ListDeps) {
		d.Listing, d.Terms, d.Reviser, d.Retire = g.listing, g.book, g.book, retirements{g.opts}
	}
	g.lst.list = func(_ int, _ string, _ contracts.Day, class string) ([]broker.Contract, error) {
		return g.answer, nil
	}
	return g
}

func (g *recRig) say(cs ...conTerm) {
	g.answer = nil
	for _, c := range cs {
		g.answer = append(g.answer, broker.Contract{ConID: c.conID, Right: c.right, Strike: c.strike, Multiplier: "100", TradingClass: "AAA"})
	}
}

// both is a call and a put of each strike, conids from base on.
func both(base int64, strikes ...string) []conTerm {
	var out []conTerm
	for _, s := range strikes {
		out = append(out, conTerm{base, "C", s}, conTerm{base + 1, "P", s})
		base += 2
	}
	return out
}

// runDay runs the job on the day, the expiry staying the same date: offset is the days from day to it.
func (g *recRig) runDay(day contracts.Day, offset int) contracts.JobResult {
	g.setDay(day)
	g.offs["AAA"] = []int{offset}
	return g.run(g.job(nil))
}

// seedTerms gives every stored contract the terms its key says, as the resolve of a new option does.
func (g *recRig) seedTerms() {
	refs, _ := g.opts.ListOptions(context.Background(), g.id("AAA"))
	for _, r := range refs {
		g.book.cur[r.InstrumentID] = store.OptionTerms{InstrumentID: r.InstrumentID, Right: r.Right, Strike: r.Strike, Multiplier: r.Multiplier}
	}
}

func (g *recRig) ref(strike, right string) openquote.OptionRef {
	refs, _ := g.opts.ListOptions(context.Background(), g.id("AAA"))
	for _, r := range refs {
		if r.Strike == strike && r.Right == right {
			return r
		}
	}
	g.t.Fatalf("no stored contract %s%s", strike, right)
	return openquote.OptionRef{}
}

func TestReconcileTermsChangeAddsVersion(t *testing.T) { // covers: A3
	t.Parallel()
	g := newRecRig(t)
	g.say(both(7001, "100", "105")...)
	require.NoError(t, errOf(g.runDay("2026-11-23", 22)))
	g.seedTerms()
	old := g.ref("100", "C")

	// IBKR now lists the same conid 7001 as the 95 call: the special dividend moved the strike
	g.say(conTerm{7001, "C", "95"}, conTerm{7002, "P", "100"}, conTerm{7003, "C", "105"}, conTerm{7004, "P", "105"})
	require.NoError(t, errOf(g.runDay("2026-11-24", 21)))

	require.Len(t, g.book.revisions, 1, "one terms change")
	require.Equal(t, old.InstrumentID, g.book.revisions[0].InstrumentID)
	require.Equal(t, "95", g.book.revisions[0].Strike)
	require.Equal(t, "100", g.book.revisions[0].Multiplier)
	require.Equal(t, contracts.Day("2026-11-24"), g.book.revisions[0].Day, "from the session day of the listing")
	require.Len(t, g.book.versions, 1, "the old version is closed")
	require.Equal(t, "100", g.book.versions[0].Strike)
	require.Equal(t, "95", g.book.cur[old.InstrumentID].Strike)
}

func TestReconcileTermsChangeExcludesCaptureAndLogs(t *testing.T) { // covers: A4
	t.Parallel()
	g := newRecRig(t)
	g.say(both(7001, "100", "105")...)
	require.NoError(t, errOf(g.runDay("2026-11-23", 22)))
	g.seedTerms()
	g.say(conTerm{7001, "C", "95"}, conTerm{7002, "P", "100"}, conTerm{7003, "C", "105"}, conTerm{7004, "P", "105"})
	g.logs = nil
	require.NoError(t, errOf(g.runDay("2026-11-24", 21)))

	require.Equal(t, contracts.Day("2026-11-24"), g.book.revisions[0].Day, "the capture is marked wrong from the change day")
	require.NotEmpty(t, g.book.revisions[0].Reason)

	var lines []string
	for _, l := range g.logs {
		if strings.Contains(l, "terms changed") && !strings.Contains(l, "summary") {
			lines = append(lines, l)
		}
	}
	require.Len(t, lines, 1, "one line for the one change: %v", g.logs)
	for _, want := range []string{"osi=AAA   261215C00095000", "conid=7001", "old_strike=100", "old_multiplier=100", "new_strike=95", "new_multiplier=100"} {
		require.Contains(t, lines[0], want)
	}
	g.logs = nil
	require.NoError(t, errOf(g.runDay("2026-11-24", 21)))
	for _, l := range g.logs {
		require.NotContains(t, l, "terms changed", "the same day again changes nothing")
	}
}

func retiredStrikes(g *recRig) map[string]bool {
	out := map[string]bool{}
	refs, _ := g.opts.ListOptions(context.Background(), g.id("AAA"))
	for _, r := range refs {
		if r.Retired {
			out[r.Strike+r.Right] = true
		}
	}
	return out
}

func TestReconcileRetiresUnlistedContract(t *testing.T) { // covers: A6
	t.Parallel()
	g := newRecRig(t)
	g.say(both(7001, "100", "105", "110")...)
	require.NoError(t, errOf(g.runDay("2026-11-23", 22)))
	require.Empty(t, retiredStrikes(g))

	g.say(both(7001, "100", "105")...) // 110 is no longer listed; 4 of 6 is a complete answer
	require.NoError(t, errOf(g.runDay("2026-11-24", 21)))
	require.Equal(t, map[string]bool{"110C": true, "110P": true}, retiredStrikes(g))

	g.say(both(7001, "100", "105", "110")...) // listed again
	require.NoError(t, errOf(g.runDay("2026-11-25", 20)))
	require.Empty(t, retiredStrikes(g), "a contract listed again is not retired")
}
func TestReconcileShortGroupRetiresNothing(t *testing.T) { // covers: A6
	t.Parallel()
	g := newRecRig(t)
	g.say(both(7001, "100", "105", "110")...)
	require.NoError(t, errOf(g.runDay("2026-11-23", 22)))

	g.say(both(7001, "100")...) // 2 of 6 is below list_min_ratio: short
	g.runDay("2026-11-24", 21)
	require.Empty(t, retiredStrikes(g), "a short group retires nothing")

	g.answer = nil // an empty answer for a group with stored contracts is short too
	g.runDay("2026-11-25", 20)
	require.Empty(t, retiredStrikes(g))
}

func TestReconcileWritesNewListedContract(t *testing.T) { // covers: A2
	t.Parallel()
	g := newRecRig(t)
	g.say(both(7001, "100", "105")...)
	require.NoError(t, errOf(g.runDay("2026-11-23", 22)))

	refs, err := g.opts.ListOptions(context.Background(), g.id("AAA"))
	require.NoError(t, err)
	require.Len(t, refs, 4, "every listed contract of the group is stored")
	for _, r := range refs {
		require.NotZero(t, r.InstrumentID)
		require.Equal(t, "AAA", r.TradingClass)
		require.Equal(t, "100", r.Multiplier)
		require.Equal(t, g.exp(22), r.Expiry)
		require.False(t, r.Retired)
	}
	// the instrument of the 100 call is the one the conid 7001 names
	want, err := g.ins.ResolveInstrument(context.Background(), store.Identifier{Scheme: "ibkr_conid", Value: "7001"}, store.InstrumentSpec{}, nil)
	require.NoError(t, err)
	require.Equal(t, want, g.ref("100", "C").InstrumentID)
}

// osiInstruments is a ResolveInstrument that rebinds as the store does: an osi that holds another conid keeps its
// instrument and the new conid joins it.
type osiInstruments struct {
	*fakeInstruments
	mu    sync.Mutex
	byOsi map[string]int64
}

func (o *osiInstruments) ResolveInstrument(ctx context.Context, key store.Identifier, spec store.InstrumentSpec, extra []store.Identifier) (int64, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.byOsi == nil {
		o.byOsi = map[string]int64{}
	}
	k := key.Scheme + ":" + key.Value
	o.fakeInstruments.mu.Lock()
	id, known := o.ids[k]
	o.fakeInstruments.mu.Unlock()
	if !known {
		for _, e := range extra {
			if held, ok := o.byOsi[e.Value]; ok {
				id, known = held, true
				o.fakeInstruments.mu.Lock()
				o.ids[k] = id
				o.fakeInstruments.mu.Unlock()
			}
		}
	}
	if !known {
		var err error
		if id, err = o.fakeInstruments.ResolveInstrument(ctx, key, spec, extra); err != nil {
			return 0, err
		}
	}
	for _, e := range extra {
		o.byOsi[e.Value] = id
	}
	return id, nil
}

func TestReconcileSameOsiNewConidRebinds(t *testing.T) { // covers: A5
	t.Parallel()
	g := newRecRig(t)
	ins := &osiInstruments{fakeInstruments: &fakeInstruments{}}
	g.book.conids = func(c int64) (int64, bool) { return ins.idOf("ibkr_conid:" + strconv.FormatInt(c, 10)) }
	g.tweak = func(d *ListDeps) {
		d.Listing, d.Terms, d.Reviser, d.Retire, d.Instruments = g.listing, g.book, g.book, retirements{g.opts}, ins
	}
	g.say(both(7001, "100", "105")...)
	require.NoError(t, errOf(g.runDay("2026-11-23", 22)))
	before := g.ref("100", "C").InstrumentID

	// the same contracts under new conids, as the COST contracts came back after 11-24
	g.say(both(8001, "100", "105")...)
	g.logs = nil
	require.NoError(t, errOf(g.runDay("2026-11-24", 21)))

	require.Equal(t, before, g.ref("100", "C").InstrumentID, "the instrument follows the osi to its new conid")
	ins.fakeInstruments.mu.Lock()
	bound := ins.ids["ibkr_conid:8001"]
	ins.fakeInstruments.mu.Unlock()
	require.Equal(t, before, bound, "the listed conid went through ResolveInstrument and was rebound to the osi's instrument")
	for _, l := range g.logs {
		require.NotContains(t, l, "instrument refused", "a rebound osi is not a refused contract")
	}
	require.Empty(t, retiredStrikes(g))
}

func (b *termsBook) InstrumentsByConID(_ context.Context, conIDs []int64) (map[int64]int64, error) {
	out := map[int64]int64{}
	for _, c := range conIDs {
		if id, ok := b.conids(c); ok {
			out[c] = id
		}
	}
	return out, nil
}

// ReviseGroupTerms revises each changed terms version of the group as the store does.
func (b *termsBook) ReviseGroupTerms(_ context.Context, revs []openquote.OptionTermsRevision) ([]int64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.groups++
	var changed []int64
	for _, r := range revs {
		t, ok := b.cur[r.InstrumentID]
		if !ok || (sameNumber(t.Strike, r.Strike) && sameNumber(t.Multiplier, r.Multiplier) &&
			(r.Right == "" || t.Right == r.Right) && (r.Expiry == "" || t.ExpirationDate == r.Expiry)) {
			continue
		}
		b.versions = append(b.versions, t)
		t.Strike, t.Multiplier = r.Strike, r.Multiplier
		if r.Right != "" {
			t.Right = r.Right
		}
		if r.Expiry != "" {
			t.ExpirationDate = r.Expiry
		}
		b.cur[r.InstrumentID] = t
		b.revisions = append(b.revisions, r)
		changed = append(changed, r.InstrumentID)
	}
	return changed, nil
}
