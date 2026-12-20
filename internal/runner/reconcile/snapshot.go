package reconcile

import (
	"context"
	"maps"
	"sync"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// snapTTL is how long a day's snapshot is trusted: after it the next read loads the day again, so the progress
// of other tasks during a long call is seen.
const snapTTL = 30 * time.Second

// dayView is one day as a call of BackfillWith reads it. present has the store's gaps applied (what presentOn
// gives); rawPresent is what the ledger holds (what the key runner reads for the input keys). The maps are
// shared and read only for the caller; only daySnaps changes them, between two keys.
type dayView struct {
	expected   []contracts.ExpectedKey
	rawPresent map[contracts.ExpectedKey]store.PresentStatus
	present    map[contracts.ExpectedKey]store.PresentStatus
	byKey      map[contracts.ExpectedKey][]store.Run
	loadedAt   time.Time
}

// daySnaps holds, for the length of one call of BackfillWith, one snapshot per day of the expected keys, the
// marks and the runs, so that no key reads the whole day again. It is never shared between calls.
type daySnaps struct {
	r    *reconciler
	mu   sync.Mutex
	days map[contracts.Day]*dayView
}

func newDaySnaps(r *reconciler) *daySnaps {
	return &daySnaps{r: r, days: map[contracts.Day]*dayView{}}
}

type snapsKey struct{}

func withDaySnaps(ctx context.Context, s *daySnaps) context.Context {
	return context.WithValue(ctx, snapsKey{}, s)
}

// daySnapsOf is the snapshots of the call ctx belongs to, nil outside a call that has them.
func daySnapsOf(ctx context.Context) *daySnaps {
	s, _ := ctx.Value(snapsKey{}).(*daySnaps)
	return s
}

// view is the snapshot of day, loaded on first use and again once it is older than snapTTL.
func (s *daySnaps) view(ctx context.Context, day contracts.Day) (*dayView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v := s.days[day]; v != nil && s.r.clk.Now().Sub(v.loadedAt) <= snapTTL {
		return v, nil
	}
	v, err := s.load(ctx, day)
	if err != nil {
		return nil, err
	}
	s.days[day] = v
	return v, nil
}

func (s *daySnaps) load(ctx context.Context, day contracts.Day) (*dayView, error) {
	expected, _, err := s.r.ledger.Expected(ctx, day)
	if err != nil {
		return nil, err
	}
	v := &dayView{expected: expected, loadedAt: s.r.clk.Now()}
	if err := s.loadPresent(ctx, day, v); err != nil {
		return nil, err
	}
	runs, err := s.r.ledger.Runs(ctx, day)
	if err != nil {
		return nil, err
	}
	v.byKey = map[contracts.ExpectedKey][]store.Run{}
	for _, run := range runs {
		v.byKey[run.Key] = append(v.byKey[run.Key], run)
	}
	return v, nil
}

func (s *daySnaps) loadPresent(ctx context.Context, day contracts.Day, v *dayView) error {
	raw, err := s.r.ledger.Present(ctx, day)
	if err != nil {
		return err
	}
	adjusted := maps.Clone(raw)
	if err := s.r.applyGaps(ctx, day, adjusted); err != nil {
		return err
	}
	v.rawPresent, v.present = raw, adjusted
	return nil
}

// presentAfterWrite reads the marks of day again, after the call wrote a run row (rec, none when its ID is
// empty) and maybe a mark, puts the row into the snapshot and returns the marks. It is the one read of the
// marks per key; the runs and the expected keys are not read again.
func (s *daySnaps) presentAfterWrite(ctx context.Context, day contracts.Day, rec store.Run) (map[contracts.ExpectedKey]store.PresentStatus, error) {
	v, err := s.view(ctx, day)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.loadPresent(ctx, day, v); err != nil {
		return nil, err
	}
	if rec.ID != "" {
		v.byKey[rec.Key] = upsertRun(v.byKey[rec.Key], rec)
	}
	return v.present, nil
}

// upsertRun puts rec into runs, replacing the row of the same ID.
func upsertRun(runs []store.Run, rec store.Run) []store.Run {
	out := append([]store.Run(nil), runs...)
	for i, r := range out {
		if r.ID == rec.ID {
			out[i] = rec
			return out
		}
	}
	return append(out, rec)
}

// upstreamDayState is the marks and the runs of day d for upstreamState: the call's snapshot when dc has one.
func (r *reconciler) upstreamDayState(
	ctx context.Context, dc *dayCtx, d contracts.Day,
) (map[contracts.ExpectedKey]store.PresentStatus, map[contracts.ExpectedKey][]store.Run, error) {
	if dc.snaps == nil {
		return r.dayState(ctx, d)
	}
	v, err := dc.snaps.view(ctx, d)
	if err != nil {
		return nil, nil, err
	}
	return v.present, v.byKey, nil
}
