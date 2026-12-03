package main

import (
	"context"
	"slices"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/runner"
)

// afterInner is an inner job that declares the upstream jobs it reads.
type afterInner struct {
	*fakeInner
	after []string
}

func (a afterInner) After() []string { return a.after }

// afterPostInner is an afterInner with a postcondition, so listed wraps it in listedPost.
type afterPostInner struct{ afterInner }

func (afterPostInner) Postcondition(context.Context, string, string, string) (bool, error) {
	return true, nil
}

// plainPostInner is an inner job with a postcondition and no After.
type plainPostInner struct{ *fakeInner }

func (plainPostInner) Postcondition(context.Context, string, string, string) (bool, error) {
	return true, nil
}

// listedOver builds a job through jobFactory.listed whose inner jobs come from mk, called once per build with the
// build number (1 at start, then one per Plan).
func listedOver(t *testing.T, mk func(n int) contracts.Job) contracts.Job {
	t.Helper()
	f := jobFactory{}.withList(activeRow("AAA"))
	n := 0
	j, err := f.listed(groupBars, func([]jobs.WatchEntry) (contracts.Job, error) {
		n++
		return mk(n), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func TestListedForwardsAfter(t *testing.T) {
	t.Parallel()
	upstreams := func(n int) []string {
		if n == 1 {
			return []string{"option_open"}
		}
		return []string{"option_open", "fred_daily"}
	}
	cases := []struct {
		name string
		mk   func(n int) contracts.Job
	}{
		{"listedWin", func(n int) contracts.Job {
			return afterInner{fakeInner: &fakeInner{runs: new([]*fakeInner)}, after: upstreams(n)}
		}},
		{"listedPost", func(n int) contracts.Job {
			return afterPostInner{afterInner{fakeInner: &fakeInner{runs: new([]*fakeInner)}, after: upstreams(n)}}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			j := listedOver(t, c.mk)
			dep, ok := j.(runner.Dependent)
			if !ok {
				t.Fatalf("%T is not a runner.Dependent: the reconciler never orders it after its upstream", j)
			}
			got := dep.After()
			if !slices.Equal(got, []string{"option_open"}) {
				t.Fatalf("After() = %v, want the inner job's [option_open]", got)
			}
			got[0] = "changed"
			if again := dep.After(); !slices.Equal(again, []string{"option_open"}) {
				t.Fatalf("After() = %v after the caller changed its copy, want [option_open]", again)
			}
			// A Plan rebuilds the inner job: After answers from the newest one.
			if _, _, err := j.Plan(context.Background(), "2026-12-03"); err != nil {
				t.Fatal(err)
			}
			if got := dep.After(); !slices.Equal(got, []string{"option_open", "fred_daily"}) {
				t.Fatalf("After() = %v after a Plan, want the newest inner job's [option_open fred_daily]", got)
			}
		})
	}
}

func TestListedWithoutAfterIsEmpty(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		mk   func(int) contracts.Job
	}{
		{"listedWin", func(int) contracts.Job { return &fakeInner{runs: new([]*fakeInner)} }},
		{"listedPost", func(int) contracts.Job { return plainPostInner{&fakeInner{runs: new([]*fakeInner)}} }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			j := listedOver(t, c.mk)
			dep, ok := j.(runner.Dependent)
			if !ok {
				t.Fatalf("%T is not a runner.Dependent", j)
			}
			if got := dep.After(); len(got) != 0 {
				t.Fatalf("After() = %v, want none for an inner job without After", got)
			}
		})
	}
}
