package main

import (
	"path/filepath"
	"testing"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/sources"
)

type fbCalendar struct{ clock.Calendar }

type fbJob struct{ contracts.Job }

// fbFactory is a factory with a session calendar, the one thing the fallback needs besides the source.
func fbFactory(t *testing.T) jobFactory {
	t.Helper()
	return jobFactory{calendarSocket: filepath.Join(t.TempDir(), "pyside.sock"), cal: fbCalendar{}}
}

type attachRec struct {
	src sources.BarSource
	cal clock.Calendar
	n   int
}

func (r *attachRec) attach(j contracts.Job, src sources.BarSource, cal clock.Calendar) (contracts.Job, error) {
	r.n++
	r.src, r.cal = src, cal
	return fbJob{j}, nil
}

func TestBarsRefreshHasFallback(t *testing.T) {
	t.Parallel()
	f := fbFactory(t)
	rec := &attachRec{}
	in := namedJob{id: jobBarsRefresh}
	got := f.withBarsFallbackIn(in, barSources, rec.attach)
	if rec.n != 1 || rec.src == nil || rec.cal == nil {
		t.Fatalf("attach calls %d source %v calendar %v", rec.n, rec.src, rec.cal)
	}
	if _, ok := got.(fbJob); !ok {
		t.Fatalf("the job returned is %T, want the one the fallback returned", got)
	}
}

func TestBarsRefreshWithoutSource(t *testing.T) {
	t.Parallel()
	f := fbFactory(t)
	rec := &attachRec{}
	in := namedJob{id: jobBarsRefresh}
	if got := f.withBarsFallbackIn(in, map[string]barSourceFunc{}, rec.attach); got != contracts.Job(in) || rec.n != 0 {
		t.Fatalf("job %v attach calls %d, want the job unchanged and no attach", got, rec.n)
	}
}

func TestBarsRefreshWithoutCalendar(t *testing.T) {
	t.Parallel()
	f := fbFactory(t)
	f.cal = nil
	rec := &attachRec{}
	in := namedJob{id: jobBarsRefresh}
	if got := f.withBarsFallbackIn(in, barSources, rec.attach); got != contracts.Job(in) || rec.n != 0 {
		t.Fatalf("job %v attach calls %d, want the job unchanged and no attach", got, rec.n)
	}
}
