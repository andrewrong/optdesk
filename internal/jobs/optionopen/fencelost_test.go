package optionopen

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner/shared"
	"github.com/andrewrong/optdesk/internal/store/openquote"
	"github.com/andrewrong/optdesk/internal/store/runview"
)

// The fence lost while a group is being quoted: the rows in hand are not flushed.
func TestPullDoesNotFlushAfterLostFence(t *testing.T) {
	// covers: A2
	t.Parallel()
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	b := newFake(100)
	b.opt = func(call int, cs []broker.Contract) ([]broker.Quote, error) {
		if call == 1 { // calls count from 0: the second chunk of the group is cut, the first is answered and not yet written
			cancel(shared.ErrFenceLost)
			return nil, ctx.Err()
		}
		return okQuotes(b.clk, cs), nil
	}
	c := newCore(b)
	c.Chunk = 2
	var targets []Target
	for i := range 4 {
		targets = append(targets, target(1, 10+i, ClassHeld, float64(95-i), "P"))
	}
	flushed := 0
	c.Flush = func(context.Context, []contracts.OptionOpen) error { flushed++; return nil }

	res := c.Pull(ctx, targets)

	require.Error(t, context.Cause(ctx), "the second chunk was never asked")
	require.NotEmpty(t, res.Rows, "the case needs rows in hand")
	require.Zero(t, flushed, "Flush calls after the fence was lost")
}

// lateWrites loses the fence at one call of the list job and keeps the writes made after that.
type lateWrites struct {
	openquote.OptionListStore
	openquote.OptionListingStore
	fakeReasons
	ctx    context.Context
	cancel context.CancelCauseFunc
	at     string
	writes []string
}

func (w *lateWrites) reach(point string) {
	if point == w.at {
		w.cancel(shared.ErrFenceLost)
	}
}

func (w *lateWrites) wrote(what string) {
	if w.ctx.Err() != nil {
		w.writes = append(w.writes, what)
	}
}

func (w *lateWrites) ListRuns(ctx context.Context, d contracts.Day) ([]openquote.ListRunRecord, error) {
	w.reach("list runs")
	return w.OptionListStore.ListRuns(ctx, d)
}

func (w *lateWrites) PutListRuns(ctx context.Context, rows []openquote.ListRunRecord) error {
	w.wrote("list runs")
	return w.OptionListStore.PutListRuns(ctx, rows)
}

func (w *lateWrites) PutLists(ctx context.Context, rows []openquote.ListRecord) error {
	w.wrote("lists")
	return w.OptionListStore.PutLists(ctx, rows)
}

func (w *lateWrites) PutListing(ctx context.Context, rows []openquote.ListingRecord) error {
	w.wrote("listing")
	return w.OptionListingStore.PutListing(ctx, rows)
}

func (w *lateWrites) ReplaceReasons(ctx context.Context, d contracts.Day, ds, subject string, rs []runview.Reason) error {
	w.wrote("reasons")
	return w.fakeReasons.ReplaceReasons(ctx, d, ds, subject, rs)
}

type cutLister struct {
	*fakeLister
	w *lateWrites
}

func (l cutLister) ListChains(ctx context.Context, c broker.Contract) ([]broker.Chain, error) {
	l.w.reach("chains")
	return l.fakeLister.ListChains(ctx, c)
}

func (l cutLister) ListContracts(
	ctx context.Context, u broker.Contract, e contracts.Day, right, class string,
) ([]broker.Contract, error) {
	l.w.reach("contracts")
	return l.fakeLister.ListContracts(ctx, u, e, right, class)
}

type cutSpot struct {
	*fakeSpot
	w *lateWrites
}

func (s cutSpot) Snapshot(ctx context.Context, k broker.Kind, cs []broker.Contract) ([]broker.Quote, error) {
	s.w.reach("snapshot")
	return s.fakeSpot.Snapshot(ctx, k, cs)
}

// The list job writes nothing after the fence is lost, wherever in the run that happens.
func TestListJobWritesNothingAfterLostFence(t *testing.T) {
	// covers: A2
	t.Parallel()
	cases := []struct {
		name, at      string
		zone, listing bool
	}{
		{name: "before the first run rows", at: "list runs", listing: true},
		{name: "during the chains", at: "chains", listing: true},
		{name: "during the listing", at: "contracts", listing: true},
		{name: "during the listing, no listing store", at: "contracts"},
		{name: "before the reasons of a zone run", at: "snapshot", zone: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			g := newLRig(t, "AAA", "BBB")
			if tc.zone {
				g = zoneRig(t, "AAA", "BBB")
			}
			ctx, cancel := context.WithCancelCause(context.Background())
			defer cancel(nil)
			w := &lateWrites{ctx: ctx, cancel: cancel, at: tc.at}
			spot := &fakeSpot{q: map[string]broker.Quote{"AAA": g.quote(100, true), "BBB": g.quote(100, true)}}
			g.tweak = func(d *ListDeps) {
				w.OptionListStore, w.OptionListingStore = d.ListStore, &fakeListing{}
				d.ListStore, d.ReasonWriter, d.Lister, d.Spot = w, w, cutLister{g.lst, w}, cutSpot{spot, w}
				if tc.listing {
					d.Listing = w
				}
			}
			j := g.job(nil)
			subject := ListSubject
			if tc.zone {
				for _, s := range g.watch {
					g.seedGroup(s, 22, 2, "90", "115")
				}
				j, subject = g.zoneJob(), "zone"
			}

			j.Run(ctx, g.day, []contracts.ExpectedKey{{DatasetID: ListDatasetID, SubjectKey: subject}})

			require.Error(t, context.Cause(ctx), "the run never reached %q", tc.at)
			require.Empty(t, w.writes, "written after the fence was lost")
		})
	}
}
