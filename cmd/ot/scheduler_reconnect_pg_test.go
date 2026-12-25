//go:build pg

package main

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/ops"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
	"github.com/jackc/pgx/v5"
)

// The database ends the session that holds the fence; the scheduler takes the fence again on a new session.
func TestSchedulerReconnectsAfterTerminateBackend(t *testing.T) {
	// covers: A7
	t.Parallel()
	reconnectAfterTerminate(t, func(f store.InstanceFence) store.InstanceFence { return f })
}

// The client reads the error of the terminated backend before the backend has freed its lock, so the first attempt
// may find the fence held.
func TestSchedulerReconnectsWhenTheTerminatedBackendStillHoldsTheLock(t *testing.T) {
	// covers: A1
	t.Parallel()
	reconnectAfterTerminate(t, func(f store.InstanceFence) store.InstanceFence { return &heldOnReconnect{InstanceFence: f} })
}

// reportingFence reports each failed attempt on failed, as flakyInst does.
type reportingFence struct {
	store.InstanceFence
	failed chan<- struct{}
}

func (f *reportingFence) TryLock(ctx context.Context, build string) (store.Fence, error) {
	fence, err := f.InstanceFence.TryLock(ctx, build)
	if err != nil {
		f.failed <- struct{}{}
	}
	return fence, err
}

// waitUpRetrying waits for the next scheduler and moves the clock on after each failed attempt. A lock that is
// never regained ends the scheduler, which fails the test.
func (r *fenceRig) waitUpRetrying(t *testing.T) {
	t.Helper()
	for {
		select {
		case <-r.up:
			return
		case err := <-r.done:
			t.Fatalf("scheduler ended: %v", err)
		case <-r.inst.failed:
			if err := r.fw.BlockUntilContext(t.Context(), 1); err != nil {
				t.Fatal(err)
			}
			r.fw.Advance(lockEvery)
		}
	}
}

// heldOnReconnect answers the second attempt, the first after the loss, as a fence still held.
type heldOnReconnect struct {
	store.InstanceFence
	tries atomic.Int32
}

func (f *heldOnReconnect) TryLock(ctx context.Context, build string) (store.Fence, error) {
	if f.tries.Add(1) == 2 {
		return nil, heldElsewhere{}
	}
	return f.InstanceFence.TryLock(ctx, build)
}

func reconnectAfterTerminate(t *testing.T, wrap func(store.InstanceFence) store.InstanceFence) {
	t.Helper()
	name := pgtest.NewDatabase(t, []string{"ot_runner"})
	r := newFenceRig(t)
	r.a.deps.openFence = func(ctx context.Context, _ string) (store.InstanceFence, error) {
		f, err := ops.OpenFence(ctx, pgtest.ConnURL(t, name, "ot_runner"))
		if err != nil {
			return nil, err
		}
		return &reportingFence{InstanceFence: wrap(f), failed: r.inst.failed}, nil
	}
	admin, err := pgx.Connect(t.Context(), pgtest.ConnURL(t, name, ""))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close(context.Background()) })
	holder := func() (pid int32) {
		t.Helper()
		if err := admin.QueryRow(t.Context(), `SELECT pid FROM pg_locks WHERE locktype = 'advisory' AND granted `+
			`AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`).Scan(&pid); err != nil {
			t.Fatalf("no holder of the lock: %v", err)
		}
		return pid
	}
	r.run(t)
	first := holder()
	// The timeout makes the call wait until the backend has gone, so its lock is free once it returns. The scheduler
	// does not wait for that: it may already have found the lock held and be waiting on the clock.
	if _, err := admin.Exec(t.Context(), `SELECT pg_terminate_backend($1, 10000)`, first); err != nil {
		t.Fatal(err)
	}
	r.waitUpRetrying(t)
	if second := holder(); second == first {
		t.Fatalf("the lock is still held by backend %d", first)
	}
	r.end(t)
}
