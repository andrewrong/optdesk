package main

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/coverage"
)

// cntCoverage counts the reads of the wrapped reader.
type cntCoverage struct {
	coverage.Reader
	cells, sessions atomic.Int32
}

func (c *cntCoverage) Cells(ctx context.Context, from, to contracts.Day) ([]coverage.Cell, error) {
	c.cells.Add(1)
	return c.Reader.Cells(ctx, from, to)
}

func (c *cntCoverage) Sessions(ctx context.Context, cal string, from, to contracts.Day) ([]coverage.Session, error) {
	c.sessions.Add(1)
	return c.Reader.Sessions(ctx, cal, from, to)
}

func countedRig(t *testing.T, gap map[string]coverage.State) (*cuRig, *cntCoverage) {
	t.Helper()
	cc := &cntCoverage{Reader: cuCoverage{days: cuDays, gap: gap}}
	return newCURig(t, cc), cc
}

var cuGaps = map[string]coverage.State{"obs.fundamental_fact": coverage.StateMissing, "obs.price_bar": coverage.StateMissing}

func TestCatchUpReadsCoverageOncePerWindow(t *testing.T) {
	t.Parallel()
	// covers: A1
	r, cc := countedRig(t, cuGaps)
	if _, err := r.host.catchUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(r.post.enqueued) == 0 {
		t.Fatal("nothing enqueued: the pass checked no task")
	}
	if got := cc.cells.Load(); got != 1 {
		t.Fatalf("Cells called %d times, want 1 for the one window", got)
	}
}

func TestCatchUpSharedCoverageSameRequests(t *testing.T) {
	t.Parallel()
	// protects existing behaviour: same requests, same order
	r, _ := countedRig(t, cuGaps)
	r.host.catchUpPass(t.Context())
	// the requests of the pass, in order, as the per-task reads gave them
	want := []string{"2026-11-02", "2026-11-03", "2026-11-04", "2026-11-05"}
	if got := r.enqueuedOf("fundamentals"); !slices.Equal(got, want) {
		t.Fatalf("fundamentals enqueued %v, want %v", got, want)
	}
	if got := r.enqueuedOf("bars_refresh"); !slices.Equal(got, []string{"2026-11-05"}) {
		t.Fatalf("bars_refresh enqueued %v, want the newest day", got)
	}
}

func TestCatchUpNextPassReadsCoverageAgain(t *testing.T) {
	t.Parallel()
	// covers: A3
	r, cc := countedRig(t, cuGaps)
	if _, err := r.host.catchUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := r.host.catchUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := cc.cells.Load(); got != 2 {
		t.Fatalf("Cells called %d times over two passes, want 2", got)
	}
}

func TestHistoryRecoveryReadsCoverageOncePerWindow(t *testing.T) {
	t.Parallel()
	// covers: A4
	r, cc := countedRig(t, map[string]coverage.State{"obs.price_bar": coverage.StateMissing, "obs.fx_rate": coverage.StateMissing})
	if err := r.host.recoverHistoryGaps(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := cc.cells.Load(); got != 1 {
		t.Fatalf("Cells called %d times in one recovery, want 1", got)
	}
}

// failOnce fails its first Cells read.
type failOnce struct {
	coverage.Reader
	calls int
}

func (f *failOnce) Cells(ctx context.Context, from, to contracts.Day) ([]coverage.Cell, error) {
	f.calls++
	if f.calls == 1 {
		return nil, errors.New("read failed")
	}
	return f.Reader.Cells(ctx, from, to)
}

func TestPassCoverageDoesNotKeepErrors(t *testing.T) {
	t.Parallel()
	// covers: A5
	f := &failOnce{Reader: cuCoverage{days: cuDays}}
	p := newPassCoverage(f)
	if _, err := p.Cells(t.Context(), "2026-11-02", "2026-11-06"); err == nil {
		t.Fatal("first read: want the error")
	}
	if _, err := p.Cells(t.Context(), "2026-11-02", "2026-11-06"); err != nil {
		t.Fatalf("second read: %v, want the failure forgotten", err)
	}
}
