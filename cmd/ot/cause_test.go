package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/store"
)

// failStatusLedger fails Status with err.
type failStatusLedger struct {
	store.SchedulerLedger
	err error
}

func (l failStatusLedger) Status(context.Context) (store.SchedulerStatus, error) {
	return store.SchedulerStatus{}, l.err
}
func (l failStatusLedger) Close() error { return nil }

func TestCandidatesOpenFailureKeepsCause(t *testing.T) { // covers: A1
	t.Parallel()
	a, _ := testApp(t, "OT_PG_DSN_PAGES=pages-dsn\n")
	a.deps.openCandidate = func(context.Context, string) (candidateStore, error) {
		return nil, errors.New("connection refused by sentinel-host")
	}
	err := candidatesCmd(a, nil)
	if err == nil || !strings.Contains(err.Error(), "open candidate store with OT_PG_DSN_PAGES failed") ||
		!strings.Contains(err.Error(), "connection refused by sentinel-host") {
		t.Fatalf("err %v", err)
	}
}

func TestNotifyFailureWrapsCause(t *testing.T) { // covers: A2
	t.Parallel()
	r := newNotifyRig(t, notifyEnv)
	cause := errors.New("ledger dial timeout")
	r.a.deps.openSchedulerLedger = func(context.Context, string) (store.SchedulerLedger, error) { return nil, cause }
	err := notifyCmd(r.a, []string{"--once"})
	if err == nil || !errors.Is(err, cause) || !strings.Contains(err.Error(), "open scheduler ledger with OT_PG_DSN_RUNNER failed") ||
		!strings.Contains(err.Error(), "ledger dial timeout") {
		t.Fatalf("err %v", err)
	}
}

func TestSchedStatusFailureKeepsCause(t *testing.T) { // covers: A3
	t.Parallel()
	r := newStatusRig(t, store.SchedulerStatus{})
	r.a.deps.openSchedulerLedger = func(context.Context, string) (store.SchedulerLedger, error) {
		return failStatusLedger{err: errors.New("relation ops.scheduler_state missing")}, nil
	}
	err := schedStatusCmd(r.a, nil)
	if err == nil || !strings.Contains(err.Error(), "read the scheduler status failed") ||
		!strings.Contains(err.Error(), "relation ops.scheduler_state missing") {
		t.Fatalf("err %v", err)
	}
}

func TestReturnedErrorRedactsDSN(t *testing.T) { // covers: A4
	t.Parallel()
	const dsn = "host=h user=sentinel-user password=sentinelpw9 dbname=db"
	a, _ := testApp(t, "OT_PG_DSN_PAGES="+dsn+"\n")
	a.deps.openCandidate = func(_ context.Context, d string) (candidateStore, error) {
		return nil, errors.New("dial " + d + ": rejected password=sentinelpw9")
	}
	err := candidatesCmd(a, nil)
	if err == nil || !strings.Contains(err.Error(), "dial") || strings.Contains(err.Error(), "sentinel-user") ||
		strings.Contains(err.Error(), "sentinelpw9") {
		t.Fatalf("err %v", err)
	}
}
