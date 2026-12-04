package main

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/ops"
)

// unmarkLedger is an opened ledger with UnmarkPresent: it records the call.
type unmarkLedger struct {
	store.OpsLedger
	day contracts.Day
	key contracts.ExpectedKey
}

func (u *unmarkLedger) Close() error { return nil }
func (u *unmarkLedger) UnmarkPresent(_ context.Context, d contracts.Day, k contracts.ExpectedKey) error {
	u.day, u.key = d, k
	return nil
}

type unmarker interface {
	UnmarkPresent(ctx context.Context, day contracts.Day, key contracts.ExpectedKey) error
}

func TestOpenLedgerWithReasonsKeepsUnmarkPresent(t *testing.T) {
	t.Parallel()
	// covers: A1
	a, _ := testApp(t, "")
	inner := &unmarkLedger{}
	a.deps.openLedger = func(context.Context, string) (store.OpsLedger, error) { return inner, nil }
	a.deps.openRuns = func(context.Context, string) (ops.RunStore, error) { return &fakeRunStore{}, nil }
	l, closeFn, err := openLedgerWithReasons(t.Context(), a.deps, "dsn")
	if err != nil {
		t.Fatal(err)
	}
	defer closeFn()
	un, ok := l.(unmarker)
	if !ok {
		t.Fatalf("%T has no UnmarkPresent", l)
	}
	k := contracts.ExpectedKey{}
	if err := un.UnmarkPresent(t.Context(), "2026-12-02", k); err != nil {
		t.Fatal(err)
	}
	if inner.day != "2026-12-02" {
		t.Fatalf("inner got day %q", inner.day)
	}
}

func TestReasonLedgerUnmarkPresentErrorsWithoutInner(t *testing.T) {
	t.Parallel()
	// covers: A2
	a, _ := testApp(t, "")
	a.deps.openLedger = func(context.Context, string) (store.OpsLedger, error) { return plainLedger{}, nil }
	a.deps.openRuns = func(context.Context, string) (ops.RunStore, error) { return &fakeRunStore{}, nil }
	l, closeFn, err := openLedgerWithReasons(t.Context(), a.deps, "dsn")
	if err != nil {
		t.Fatal(err)
	}
	defer closeFn()
	un, ok := l.(unmarker)
	if !ok {
		t.Fatalf("%T has no UnmarkPresent", l)
	}
	if err := un.UnmarkPresent(t.Context(), "2026-12-02", contracts.ExpectedKey{}); err == nil {
		t.Fatal("UnmarkPresent of a ledger without it returned no error")
	}
}
