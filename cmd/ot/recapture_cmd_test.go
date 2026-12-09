package main

import (
	"context"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/store/jobrequest"
)

// rcOpenPoster is a request store that, like the real one, lists what it holds as queued, and that stores whatever it
// is asked to: it holds no rule against a twin of its own, so the command must not ask twice.
type rcOpenPoster struct{ *enqPoster }

func (p rcOpenPoster) Recent(context.Context, int) ([]jobrequest.Row, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []jobrequest.Row
	for i, r := range p.reqs {
		out = append(out, jobrequest.Row{ID: int64(i + 1), Request: r, State: jobrequest.StateQueued})
	}
	return out, nil
}

// covers: A5
func TestRecaptureNotQueuedTwice(t *testing.T) {
	t.Parallel()
	p := &enqPoster{}
	a, out, _ := enqueueApp(t, p)
	a.deps.ext = map[string]any{jobConsoleExtKey: jobRequestOpeners{
		Poster: func(context.Context, string) (jobrequest.Poster, error) { return rcOpenPoster{p}, nil },
	}}
	for range 2 {
		if err := recaptureCmd(a, []string{"--market", "us", "--symbol", "AAPL", "--day", "2026-11-05"}); err != nil {
			t.Fatal(err)
		}
	}
	if len(p.reqs) != 1 {
		t.Fatalf("stored %d requests, want 1: %+v", len(p.reqs), p.reqs)
	}
	if r := p.reqs[0]; r.JobID != "option_recapture" || r.Scope != "AAPL" || r.Day != "2026-11-05" {
		t.Errorf("request %+v", r)
	}
	if !strings.Contains(out.String(), "outcome=existing") {
		t.Errorf("stdout %q lacks outcome=existing", out.String())
	}
	// Another scope and another market are other requests.
	for _, args := range [][]string{{"--market", "us"}, {"--market", "jp", "--symbol", "7203"}} {
		if err := recaptureCmd(a, append(args, "--day", "2026-11-05")); err != nil {
			t.Fatal(err)
		}
	}
	if len(p.reqs) != 3 {
		t.Errorf("stored %d requests, want 3", len(p.reqs))
	}
}
