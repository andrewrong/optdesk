package main

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/optioncandidates"
	"github.com/andrewrong/optdesk/internal/store/openquote"
)

// exclusionStub is the exclusion store the opener returns; the job only reads it and the run closes it.
type exclusionStub struct {
	openquote.CaptureExclusionReader
	closed *atomic.Int32
}

func (s exclusionStub) Close() error { s.closed.Add(1); return nil }

// covers: A8
// Production assembly opens the exclusion reader with the pages DSN, hands it to the job as CandidateStores.Exclusions
// and closes it with the run.
func TestCandidatesWiringPassesExclusionReader(t *testing.T) {
	t.Parallel()
	a, logs := testApp(t, candidateEnv)
	var cl, rw atomic.Int32
	var got optioncandidates.CandidateStores
	var dsn string
	a.deps.openCandidateRW = func(context.Context, string) (candidateRW, error) { return &fakeCandidateRW{closed: &rw}, nil }
	a.deps.newCandidateRule = func() compute.OptionCandidates { return fakeRule{} }
	a.deps.openCaptureExclusion = func(_ context.Context, d string) (openquote.CaptureExclusionStore, error) {
		dsn = d
		return exclusionStub{closed: &cl}, nil
	}
	a.deps.newOptionCandidates = func(st optioncandidates.CandidateStores, _ compute.OptionCandidates, _ []jobs.WatchEntry, _ clock.Clock) (contracts.Job, error) {
		got = st
		return candJobStub{id: jobOptionCandidates}, nil
	}
	f := jobFactory{d: a.deps}.withList(listRowsOf(jobs.WatchEntry{Market: "US", Contract: broker.Contract{Symbol: "AAA"}})...)
	extra := &closerSet{}
	cfg := runOnceConfig{candidateDSN: "cand-dsn", pagesDSN: "pages-dsn"}
	if j, err := a.candidateJob(context.Background(), cfg, &f, extra); err != nil || j == nil {
		t.Fatalf("candidateJob: %v %v\n%s", j, err, logs)
	}
	if dsn != "pages-dsn" || got.Exclusions == nil {
		t.Fatalf("dsn %q exclusions %v", dsn, got.Exclusions)
	}
	for _, c := range extra.cs {
		_ = c.Close()
	}
	if cl.Load() != 1 {
		t.Fatalf("exclusion store closed %d times", cl.Load())
	}
}
