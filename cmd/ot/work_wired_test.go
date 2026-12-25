package main

import (
	"context"
	"slices"
	"testing"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/coverage"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
	"github.com/andrewrong/optdesk/internal/store/observationmem"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// The scheduler turns the work ledger on: its console asks for the bars and the rate of a world without any row.
func TestBarsAndRateLedgerWired(t *testing.T) {
	t.Parallel()
	prod := depsOf[workLedgerDeps](newDeps(), extWorkLedger)
	if prod.openWork == nil || prod.openSource == nil {
		t.Fatalf("production deps %+v", prod)
	}
	r, _ := consoleSchedRig(t, &jcQueue{log: &jcLog{}}, nil)
	clk := clockwork.NewFakeClockAt(fwNow)
	r.fw = clk
	post := &cgPoster{clk: clk}
	o, ok := jobRequestOpenersOf(r.a.deps)
	if !ok {
		t.Fatal("no openers")
	}
	o.Poster = func(context.Context, string) (jobrequest.Poster, error) { return post, nil }
	r.a.deps.ext[jobConsoleExtKey] = o
	items := &wlItems{items: map[workitem.Key]workitem.Item{}}
	var dsn string
	r.a.deps.ext[extWorkLedger] = workLedgerDeps{
		openWork: func(_ context.Context, got string) (workitem.Store, error) {
			dsn = got
			return items, nil
		},
		openSource: func(context.Context, *app, string) (observationSource, func()) {
			return observationmem.NewMemory(nil), func() {}
		},
	}
	r.a.deps.ext[extDataHealth] = dataHealthDeps{openCoverage: func(context.Context, string) (coverage.Reader, error) {
		return cuCoverage{}, nil
	}}
	r.a.deps.newCalendar = func(clock.SessionSource) clock.Calendar { return fwCalendar{} }
	done := r.start()
	r.waitStarted(t, done)
	defer func() { _ = r.stop(t, done) }()
	rec, ok := r.sched.rec.(*consoleReconciler)
	if !ok || rec.host == nil {
		t.Fatalf("no console host in %T", r.sched.rec)
	}
	// The rig builds no bars or rate job: stand-ins plan the keys the real ones do.
	jobs, bf, _ := rec.host.current()
	bar := []contracts.ExpectedKey{{DatasetID: barsDataset, SubjectKey: fwKey}}
	rec.host.set(append(slices.Clone(jobs), cuJob{id: "bars_refresh", keys: bar}, cuJob{id: "bars_refresh_jp", keys: bar},
		cuJob{id: "fx_refresh", keys: []contracts.ExpectedKey{{DatasetID: fxDataset, SubjectKey: "USDJPY"}}}), bf)
	if _, err := rec.host.ConsoleTurn(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	var asked []string
	for _, q := range post.requests() {
		asked = append(asked, q.JobID)
	}
	for _, job := range []string{"bars_refresh", "bars_refresh_jp", "fx_refresh"} {
		if !slices.Contains(asked, job) {
			t.Errorf("%s not asked: %v", job, asked)
		}
	}
	if dsn != "run-dsn" || len(items.items) == 0 {
		t.Errorf("ledger opened with %q, %d items", dsn, len(items.items))
	}
}
