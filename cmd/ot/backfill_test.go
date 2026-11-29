package main

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store"
)

// backfillApp is a real-profile app with fake stores and the given fake backfiller.
func backfillApp(t *testing.T, env string, f *fakeBackfiller) (a *app, opened, closed *atomic.Int32, errb interface{ String() string }) {
	t.Helper()
	app, log := testApp(t, env)
	opened, closed = new(atomic.Int32), new(atomic.Int32)
	var got contracts.Day
	runOnceFakes(app, opened, closed, &got)
	fakeBackfillDeps(app, f, &fakeKeySyncer{})
	return app, opened, closed, log
}

// backfillAppOnly is backfillApp for a test that reads none of the counters or the log.
func backfillAppOnly(t *testing.T, env string, f *fakeBackfiller) *app {
	t.Helper()
	a, _ := testApp(t, env)
	var got contracts.Day
	runOnceFakes(a, new(atomic.Int32), new(atomic.Int32), &got)
	fakeBackfillDeps(a, f, &fakeKeySyncer{})
	return a
}

// fakeKeySyncer records the days SyncKeys was called with.
type fakeKeySyncer struct {
	mu   sync.Mutex
	days []contracts.Day
	err  error
}

func (g *fakeKeySyncer) SyncKeys(_ context.Context, day contracts.Day) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.days = append(g.days, day)
	return g.err
}

// fakeBackfillDeps wires the deps ot backfill reads: the reconciler pair returning f, the scheduler ledger and the key gap syncer.
func fakeBackfillDeps(a *app, f *fakeBackfiller, g *fakeKeySyncer) {
	a.deps.newFwClock = func() clockwork.Clock { return clockwork.NewFakeClock() }
	a.deps.openSchedulerLedger = func(context.Context, string) (store.SchedulerLedger, error) { return &fakeSchedLedger{}, nil }
	a.deps.newKeyRunner = func(store.OpsLedger, store.SchedulerLedger, clockwork.Clock) runner.KeyRunner { return nil }
	a.deps.newReconciler = func(
		store.OpsLedger, store.SchedulerLedger, clock.Calendar, clockwork.Clock, []contracts.Job, runner.WindowRule, runner.KeyRunner,
	) (runner.Reconciler, runner.Backfiller) {
		return nil, f
	}
	a.deps.newKeyGapSyncer = func(store.OpsLedger, store.SchedulerLedger, clockwork.Clock) runner.KeyGapSyncer { return g }
}

func TestBackfillFlags(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		args []string
		demo bool
		want string
	}{
		{"no day", nil, false, "--day"},
		{"bad day", []string{"--day", "2026-13-40"}, false, "2026-13-40"},
		{"demo", []string{"--day", "2026-11-04"}, true, "backfill needs a real profile; the demo profile opens no store"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeBackfiller{}
			a, opened, _, _ := backfillApp(t, fullEnv, f)
			if tc.demo {
				a.profile.Name = "demo"
			}
			err := backfillWired(a, tc.args)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err %v, want text %q", err, tc.want)
			}
			if opened.Load() != 0 || len(f.days) != 0 {
				t.Fatalf("opened %d calls %d", opened.Load(), len(f.days))
			}
		})
	}
}

func TestBackfillCallsRunner(t *testing.T) {
	t.Parallel()
	t.Run("success", func(t *testing.T) {
		f := &fakeBackfiller{res: runner.BackfillResult{Keys: []runner.KeyRun{{
			Key: contracts.ExpectedKey{DatasetID: "d", SubjectKey: "s"}, Group: runner.GroupRan, Mark: "present", Usable: 3}}}}
		a, opened, closed, _ := backfillApp(t, fullEnv, f)
		if err := backfillWired(a, []string{"--day", "2026-11-04"}); err != nil {
			t.Fatal(err)
		}
		if len(f.days) != 1 || f.days[0] != "2026-11-04" || f.datasets[0] != nil {
			t.Fatalf("calls %v %v", f.days, f.datasets)
		}
		if opened.Load() == 0 || opened.Load() != closed.Load() {
			t.Fatalf("opened %d closed %d", opened.Load(), closed.Load())
		}
	})
	t.Run("dataset", func(t *testing.T) {
		f := &fakeBackfiller{}
		a, _, _, _ := backfillApp(t, fullEnv, f)
		if err := backfillWired(a, []string{"--day", "2026-11-04", "--dataset", "fred_series"}); err != nil {
			t.Fatal(err)
		}
		if len(f.datasets) != 1 || len(f.datasets[0]) != 1 || f.datasets[0][0] != "fred_series" {
			t.Fatalf("datasets %v", f.datasets)
		}
	})
	t.Run("runner error", func(t *testing.T) {
		a, opened, closed, _ := backfillApp(t, fullEnv, &fakeBackfiller{err: errors.New("boom")})
		if err := backfillWired(a, []string{"--day", "2026-11-04"}); err == nil {
			t.Fatal("want an error")
		}
		if opened.Load() == 0 || opened.Load() != closed.Load() {
			t.Fatalf("opened %d closed %d", opened.Load(), closed.Load())
		}
	})
}

func TestBackfillAheadDay(t *testing.T) {
	t.Parallel()
	key := contracts.ExpectedKey{DatasetID: "fred_series", SubjectKey: "DGS10"}
	f := &fakeBackfiller{res: runner.BackfillResult{InWindow: []contracts.ExpectedKey{key}}}
	a, _, _, _ := backfillApp(t, fullEnv, f)
	var opened, closed atomic.Int32
	withCursor(a, &opened, &closed, "2026-03-03", nil)
	if err := backfillWired(a, []string{"--day", "2026-03-09"}); err != nil {
		t.Fatalf("a day past the fake cursor: %v", err)
	}
	if len(f.days) != 1 || f.days[0] != "2026-03-09" {
		t.Fatalf("calls %v", f.days)
	}
}

func TestBackfillSyncsGaps(t *testing.T) {
	t.Parallel()
	f := &fakeBackfiller{}
	a := backfillAppOnly(t, fullEnv, f)
	g := &fakeKeySyncer{}
	fakeBackfillDeps(a, f, g)
	if err := backfillWired(a, []string{"--day", "2026-03-04"}); err != nil {
		t.Fatal(err)
	}
	if len(g.days) != 1 || g.days[0] != "2026-03-04" {
		t.Fatalf("SyncKeys days %v", g.days)
	}
	g2 := &fakeKeySyncer{err: errors.New("sentinel-pw")}
	fakeBackfillDeps(a, f, g2)
	err := backfillWired(a, []string{"--day", "2026-03-04"})
	if err == nil {
		t.Fatal("want the sync error")
	}
}

func TestBackfillNoFence(t *testing.T) {
	t.Parallel()
	f := &fakeBackfiller{}
	a := backfillAppOnly(t, fullEnv, f)
	a.deps.openFence = func(context.Context, string) (store.InstanceFence, error) {
		t.Error("openFence called")
		return nil, errors.New("no fence")
	}
	if err := backfillWired(a, []string{"--day", "2026-03-04"}); err != nil {
		t.Fatal(err)
	}
	if len(f.days) != 1 {
		t.Fatalf("calls %v", f.days)
	}
}
