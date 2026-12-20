package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/optioncandidates"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store"
)

// recInner is an inner job that can recompute; it records the symbols it was built with at each Recompute.
type recInner struct {
	*fakeInner
	log *[]string
}

func (r recInner) Recompute(_ context.Context, _ contracts.Day, _ []string,
	_ func(context.Context, contracts.Day) ([]store.Candidate, error)) contracts.JobResult {
	*r.log = append(*r.log, strings.Join(r.symbols, ","))
	return contracts.JobResult{Returned: 7, Usable: 7}
}

type recPostInner struct{ recInner }

func (recPostInner) Postcondition(context.Context, string, string, string) (bool, error) {
	return true, nil
}

func entrySymbols(es []jobs.WatchEntry) []string {
	var out []string
	for _, e := range es {
		out = append(out, e.Contract.Symbol)
	}
	return out
}

// covers: A4
func TestListedRecomputeUsesCurrentList(t *testing.T) {
	t.Parallel()
	var log []string
	f := jobFactory{}.withList(activeRow("AAA"))
	reader := f.list.(*fakeListReader)
	j, err := f.listed(groupBars, func(es []jobs.WatchEntry) (contracts.Job, error) {
		return recInner{fakeInner: &fakeInner{symbols: entrySymbols(es), runs: new([]*fakeInner)}, log: &log}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	rc, ok := j.(optioncandidates.Recomputer)
	if !ok {
		t.Fatalf("%T has no Recompute", j)
	}
	reader.rows = append(reader.rows, activeRow("BBB"))
	if res := rc.Recompute(t.Context(), "2026-11-12", []string{"BBB"}, nil); res.Err != nil || res.Returned != 7 {
		t.Fatalf("result %+v", res)
	}
	if !slices.Equal(log, []string{"AAA,BBB"}) {
		t.Fatalf("inner recomputed with %v, want the current list AAA,BBB", log)
	}
	// a failed read: a typed error, the inner Recompute is not called
	log = nil
	reader.err = errors.New("db down")
	res := rc.Recompute(t.Context(), "2026-11-12", []string{"BBB"}, nil)
	if res.Err == nil || len(log) != 0 {
		t.Fatalf("err %v, inner calls %v; want a typed error and no call", res.Err, log)
	}
}

// covers: A5
func TestListedOffersRecomputeOnlyWhenInnerHasIt(t *testing.T) {
	t.Parallel()
	var log []string
	plain := func() *fakeInner { return &fakeInner{runs: new([]*fakeInner)} }
	cases := []struct {
		name          string
		inner         contracts.Job
		wantRecompute bool
		wantPost      bool
	}{
		{"neither", plain(), false, false},
		{"post only", plainPostInner{plain()}, false, true},
		{"recompute only", recInner{plain(), &log}, true, false},
		{"both", recPostInner{recInner{plain(), &log}}, true, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			j := listedOver(t, func(int) contracts.Job { return c.inner })
			if _, ok := j.(optioncandidates.Recomputer); ok != c.wantRecompute {
				t.Errorf("Recomputer = %v, want %v", ok, c.wantRecompute)
			}
			if _, ok := j.(runner.Postcondition); ok != c.wantPost {
				t.Errorf("Postcondition = %v, want %v", ok, c.wantPost)
			}
			if _, ok := listedOf(j); !ok {
				t.Errorf("listedOf does not know %T", j)
			}
		})
	}
}
