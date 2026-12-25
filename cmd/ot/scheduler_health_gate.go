package main

import (
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/jonboulle/clockwork"
)

// healthGate is the handler of the health port for the whole life of the process. While a lost fence is being
// taken again it answers 200 "reconnecting" for reconnectLimit, so that a keeper does not restart a process
// that is about to go on, and 503 after it. Otherwise it answers for the scheduler of the session.
type healthGate struct {
	ln  net.Listener
	clk clockwork.Clock

	mu    sync.Mutex
	sched runner.Scheduler
	since time.Time    // when the fence was lost; zero while it is held
	srv   *http.Server // nil until the port first has something to say
}

// running makes s the scheduler the port answers for and ends the reconnect.
func (g *healthGate) running(s runner.Scheduler) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.sched, g.since = s, time.Time{}
	g.serve()
}

// lost says the fence is gone and returns when it went: the instant of the first call since the last running.
func (g *healthGate) lost() time.Time {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.since.IsZero() {
		g.since = g.clk.Now()
	}
	g.serve()
	return g.since
}

// serve starts the server once; the caller holds mu. It stays up until close.
func (g *healthGate) serve() {
	if g.srv != nil {
		return
	}
	srv := &http.Server{Handler: g, ReadHeaderTimeout: 5 * time.Second}
	g.srv = srv
	go func() { _ = srv.Serve(g.ln) }()
}

func (g *healthGate) close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.srv != nil {
		_ = g.srv.Close()
	}
}

func (g *healthGate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	s, since := g.sched, g.since
	g.mu.Unlock()
	switch {
	case since.IsZero():
		healthHandler(s, g.clk).ServeHTTP(w, r)
	case r.URL.Path != "/health" || r.Method != http.MethodGet || g.clk.Since(since) >= reconnectLimit:
		http.Error(w, "unhealthy", http.StatusServiceUnavailable)
	default:
		_, _ = w.Write([]byte("reconnecting\n"))
	}
}
