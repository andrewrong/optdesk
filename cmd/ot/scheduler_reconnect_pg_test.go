//go:build pg

package main

import (
	"context"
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
	name := pgtest.NewDatabase(t, []string{"ot_runner"})
	r := newFenceRig(t)
	r.a.deps.openFence = func(ctx context.Context, _ string) (store.InstanceFence, error) {
		return ops.OpenFence(ctx, pgtest.ConnURL(t, name, "ot_runner"))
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
	// The timeout makes the call wait until the backend has gone, so its lock is free for the first attempt.
	if _, err := admin.Exec(t.Context(), `SELECT pg_terminate_backend($1, 10000)`, first); err != nil {
		t.Fatal(err)
	}
	r.waitUp(t)
	if second := holder(); second == first {
		t.Fatalf("the lock is still held by backend %d", first)
	}
	r.end(t)
}
