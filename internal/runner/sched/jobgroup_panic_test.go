package sched

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/jonboulle/clockwork"
)

// The real log of a job that panicked in the scheduler process (testdata/scheduler_panic.txt): the
// panic took the whole process down and the run was left "crashed".
func TestJobPanicSampleIsReal(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile("testdata/scheduler_panic.txt")
	if err != nil || !strings.Contains(string(b), "[recovered, repanicked]") {
		t.Fatalf("sample missing or changed: %v", err)
	}
}

// covers: A1
func TestJobPanicIsolated(t *testing.T) {
	t.Parallel()
	g := newJobGroup(clockwork.NewFakeClockAt(tickerStart))
	t.Cleanup(func() { g.cancel(nil) })

	var mu sync.Mutex
	var cleaned, other bool
	g.spawn("bad", func(context.Context) {
		defer func() { mu.Lock(); cleaned = true; mu.Unlock() }() // the run's own close/unlock defers
		var s []int
		_ = s[0] // index out of range, as in the sample
	})
	g.spawn("good", func(context.Context) { mu.Lock(); other = true; mu.Unlock() })
	<-g.done()

	mu.Lock()
	defer mu.Unlock()
	if !cleaned || !other {
		t.Fatalf("cleaned=%v other=%v, want both: the panic ends only its own run, after its defers", cleaned, other)
	}
}

// covers: A2
func TestJobPanicLogged(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	g := newJobGroup(clockwork.NewFakeClockAt(tickerStart))
	g.log = slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	t.Cleanup(func() { g.cancel(nil) })
	g.spawn("optioncandidates_jp", func(context.Context) { panic("boom") })
	<-g.done()

	out := buf.String()
	for _, want := range []string{"level=ERROR", "optioncandidates_jp", "boom", "goroutine", "jobgroup_panic_test.go"} {
		if !strings.Contains(out, want) {
			t.Fatalf("log lacks %q:\n%s", want, out)
		}
	}
}
