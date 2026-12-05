package optionopen

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"

	"github.com/stretchr/testify/require"

	"github.com/andrewrong/optdesk/internal/store/openquote"
)

// fakeListing is an openquote.OptionListingStore with the key of the real table.
type fakeListing struct {
	mu   sync.Mutex
	byID map[string]openquote.ListingRecord
}

func listingKey(r openquote.ListingRecord) string {
	return fmt.Sprintf("%s|%d|%s|%s|%s|%d", r.SessionDay, r.UnderlyingID, r.Expiry, r.Class, r.Right, r.ConID)
}

func (f *fakeListing) PutListing(_ context.Context, rows []openquote.ListingRecord) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.byID == nil {
		f.byID = map[string]openquote.ListingRecord{}
	}
	for _, r := range rows {
		f.byID[listingKey(r)] = r
	}
	return nil
}

func (f *fakeListing) all() []openquote.ListingRecord {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []openquote.ListingRecord
	for _, r := range f.byID {
		out = append(out, r)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].ConID < out[b].ConID })
	return out
}

func TestPreopenAsksEachRightOnceAndStoresListing(t *testing.T) { // covers: A1
	t.Parallel()
	g := newLRig(t, "AAA")
	g.offs["AAA"] = []int{22}
	listing := &fakeListing{}
	g.tweak = func(d *ListDeps) { d.Listing = listing }
	require.NoError(t, errOf(g.run(g.job(nil))))

	e := string(g.exp(22))
	require.Equal(t, []string{"AAA@" + e + ":C", "AAA@" + e + ":P"}, g.lst.rightCalls,
		"one request for the call side and one for the put side, never both rights at once")

	rows := listing.all()
	require.Len(t, rows, 6, "every contract of both answers is stored")
	id := g.id("AAA")
	rights := map[string]int{}
	for _, r := range rows {
		require.Equal(t, g.day, r.SessionDay)
		require.Equal(t, id, r.UnderlyingID)
		require.Equal(t, g.exp(22), r.Expiry)
		require.Equal(t, "AAA", r.Class)
		require.Equal(t, "100", r.Multiplier)
		require.NotZero(t, r.ConID)
		require.False(t, r.ListedAt.IsZero())
		rights[r.Right]++
	}
	require.Equal(t, map[string]int{"C": 3, "P": 3}, rights)
}

// LastListedDay is the latest stored session day of the conid with the strike.
func (f *fakeListing) LastListedDay(_ context.Context, conID int64, strike string) (contracts.Day, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var day contracts.Day
	for _, r := range f.byID {
		if r.ConID == conID && sameNumber(r.Strike, strike) && r.SessionDay > day {
			day = r.SessionDay
		}
	}
	return day, day != "", nil
}
