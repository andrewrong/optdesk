package main

import (
	"context"
	"slices"
	"testing"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/store/coverage"
	"github.com/andrewrong/optdesk/internal/store/fillprogress"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
	"github.com/andrewrong/optdesk/internal/store/observationmem"
)

// The scheduler turns the fill pass on: its console asks for the bars and the rate of a world without any row.
func TestFillPassWired(t *testing.T) {
	t.Parallel()
	// covers: A7
	prod := depsOf[fillPassDeps](newDeps(), extFillPass)
	if prod.openProgress == nil || prod.openSource == nil {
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
	progress := newFWProgress()
	var dsn string
	r.a.deps.ext[extFillPass] = fillPassDeps{
		openProgress: func(_ context.Context, got string) (fillprogress.Store, error) {
			dsn = got
			return progress, nil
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
	if dsn != "run-dsn" || len(progress.rows) == 0 {
		t.Errorf("progress opened with %q, %d rows", dsn, len(progress.rows))
	}
}
