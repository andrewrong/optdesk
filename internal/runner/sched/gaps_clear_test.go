package sched

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner/shared"
	"github.com/andrewrong/optdesk/internal/store"
)

// oldDay is a day before the synced one, syncedDay.
const (
	oldDay    = contracts.Day("2026-12-21")
	syncedDay = contracts.Day("2026-12-23")
)

// countingOps counts the reads of each day; fail, when set, is the error of the next Present of oldDay. It is
// also the gap reader, which knows no contract key.
type countingOps struct {
	*gapOps
	runsOf, presentOf, statesOf map[contracts.Day]int
	fail                        error
}

func (o *countingOps) Runs(ctx context.Context, day contracts.Day) ([]store.Run, error) {
	o.runsOf[day]++
	return o.gapOps.Runs(ctx, day)
}

func (o *countingOps) Present(ctx context.Context, day contracts.Day) (map[contracts.ExpectedKey]store.PresentStatus, error) {
	o.presentOf[day]++
	if err := o.fail; err != nil && day == oldDay {
		o.fail = nil
		return nil, err
	}
	return o.gapOps.Present(ctx, day)
}

func (o *countingOps) KeyStates(_ context.Context, day contracts.Day) (map[contracts.ExpectedKey]shared.KeyState, error) {
	o.statesOf[day]++
	return nil, nil
}

// oldReads are the Runs, Present and KeyStates reads of oldDay.
func (o *countingOps) oldReads() [3]int {
	return [3]int{o.runsOf[oldDay], o.presentOf[oldDay], o.statesOf[oldDay]}
}

type clearRig struct {
	*gapRig
	count *countingOps
}

// newClearRig has one open expired gap of oldDay per dataset, each with a key that ended retryable.
func newClearRig(t *testing.T, datasets ...string) clearRig {
	t.Helper()
	r := newGapRig(utc("2026-12-23T00:30:00Z"))
	c := &countingOps{gapOps: r.ops, runsOf: map[contracts.Day]int{}, presentOf: map[contracts.Day]int{},
		statesOf: map[contracts.Day]int{}}
	r.syn = NewGapSyncer(c, r.led, r.clk)
	WithGapReader(r.syn, c)
	for _, id := range datasets {
		r.ops.windows[id] = utc("2026-12-21T21:00:00Z")
		r.ops.runs[oldDay] = append(r.ops.runs[oldDay], endedRetryable(oldDay, clearKey(id)))
		if err := r.led.PutGap(t.Context(), store.Gap{DatasetID: id, Day: oldDay, Reason: gapExpired}); err != nil {
			t.Fatal(err)
		}
	}
	return clearRig{gapRig: r, count: c}
}

func clearKey(dataset string) contracts.ExpectedKey {
	return contracts.ExpectedKey{DatasetID: dataset, SubjectKey: "a"}
}

func (r clearRig) syncToday(t *testing.T) {
	t.Helper()
	if err := r.syn.Sync(t.Context(), syncedDay, nil); err != nil {
		t.Fatal(err)
	}
}

func (r clearRig) openDatasets() []string {
	var out []string
	for _, g := range r.led.gaps() {
		out = append(out, g.DatasetID)
	}
	return out
}

func TestClearRecoveredReadsEachDayOnce(t *testing.T) {
	t.Parallel()
	// covers: A1
	r := newClearRig(t, "ds1", "ds2", "ds3")
	r.ops.mark(clearKey("ds1"), store.StatusPresent)
	r.ops.mark(clearKey("ds3"), store.StatusPresent)
	r.syncToday(t)
	if got := r.count.oldReads(); got != [3]int{1, 1, 1} {
		t.Errorf("Runs, Present, KeyStates reads of the old day = %v, want one each", got)
	}
	if got := r.openDatasets(); !slices.Equal(got, []string{"ds2"}) {
		t.Errorf("open gaps = %v, want only the dataset still missing", got)
	}
}

func TestClearRecoveredOncePerDay(t *testing.T) {
	t.Parallel()
	// covers: A2
	r := newClearRig(t, "ds1")
	r.syncToday(t)
	first := r.count.oldReads()
	r.clk.Advance(23 * time.Hour) // 23:30 of the same UTC day
	r.syncToday(t)
	r.syncToday(t)
	if got := r.count.oldReads(); got != first {
		t.Errorf("reads of the old day = %v after later Syncs of the same day, want %v", got, first)
	}
}

func TestClearRecoveredNextDayClears(t *testing.T) {
	t.Parallel()
	// covers: A3
	r := newClearRig(t, "ds1")
	r.syncToday(t)
	r.ops.mark(clearKey("ds1"), store.StatusPresent)
	r.syncToday(t)
	if got := r.openDatasets(); !slices.Equal(got, []string{"ds1"}) {
		t.Fatalf("open gaps = %v, the old day was already checked today", got)
	}
	r.clk.Advance(23*time.Hour + 30*time.Minute) // 00:00 of the next UTC day
	r.syncToday(t)
	if got := r.openDatasets(); len(got) != 0 {
		t.Errorf("open gaps = %v on the next day, want none", got)
	}
}

func TestClearRecoveredRetriesAfterError(t *testing.T) {
	t.Parallel()
	// covers: A4
	r := newClearRig(t, "ds1")
	r.ops.mark(clearKey("ds1"), store.StatusPresent)
	boom := errors.New("boom")
	r.count.fail = boom
	if err := r.syn.Sync(t.Context(), syncedDay, nil); !errors.Is(err, boom) {
		t.Fatalf("Sync error = %v, want the read error", err)
	}
	r.syncToday(t)
	if got := r.openDatasets(); len(got) != 0 {
		t.Errorf("open gaps = %v after the next Sync, want none", got)
	}
}

func TestClearRecoveredSkipsFinalDatasets(t *testing.T) {
	t.Parallel()
	// covers: A5
	for _, c := range []struct {
		name      string
		datasets  []string
		wantReads [3]int
		wantOpen  []string
	}{
		{"only final datasets", []string{"final1", "final2"}, [3]int{}, []string{"final1", "final2"}},
		{"final beside a fillable one", []string{"final1", "ds1"}, [3]int{1, 1, 1}, []string{"final1"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := newClearRig(t, c.datasets...)
			WithFinalDatasets(r.syn, func(id string) bool { return strings.HasPrefix(id, "final") })
			for _, id := range c.datasets {
				r.ops.mark(clearKey(id), store.StatusPresent)
			}
			r.syncToday(t)
			if got := r.count.oldReads(); got != c.wantReads {
				t.Errorf("Runs, Present, KeyStates reads of the old day = %v, want %v", got, c.wantReads)
			}
			if got := r.openDatasets(); !slices.Equal(got, c.wantOpen) {
				t.Errorf("open gaps = %v, want %v", got, c.wantOpen)
			}
		})
	}
}
