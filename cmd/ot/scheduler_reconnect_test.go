package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/sched"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/jonboulle/clockwork"
)

var errDBDown = errors.New("connect postgres://sentinel-user:sentinel-pw@h/db: refused")

// heldElsewhere is what TryLock answers while another session holds the fence.
type heldElsewhere struct{}

func (heldElsewhere) Error() string { return "the fence is held by another scheduler" }
func (heldElsewhere) Held() bool    { return true }

// flakyInst is an InstanceFence that hands out a new fence on each success. script is answered first, one
// error per call, then always (nil: success). Each failed call is reported on failed.
type flakyInst struct {
	mu     sync.Mutex
	script []error
	always error
	fences []*fakeFence
	tries  int
	failed chan struct{}
}

func (f *flakyInst) TryLock(context.Context, string) (store.Fence, error) {
	f.mu.Lock()
	f.tries++
	err := f.always
	if len(f.script) > 0 {
		err, f.script = f.script[0], f.script[1:]
	}
	if err != nil {
		f.mu.Unlock()
		f.failed <- struct{}{}
		return nil, err
	}
	defer f.mu.Unlock()
	fence := &fakeFence{lost: make(chan struct{})}
	f.fences = append(f.fences, fence)
	return fence, nil
}

// lose sets what the next calls answer and closes Lost of the fence in use.
func (f *flakyInst) lose(always error, script ...error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.always, f.script = always, script
	close(f.fences[len(f.fences)-1].lost)
}

// loopSched is a scheduler that runs until its context ends or its fence is lost, as the ticker does.
type loopSched struct {
	fakeSched
	r *fenceRig
}

func (s *loopSched) Run(ctx context.Context) error {
	if n := s.r.running.Add(1); n > s.r.maxRunning.Load() {
		s.r.maxRunning.Store(n)
	}
	defer s.r.running.Add(-1)
	s.r.up <- struct{}{}
	select {
	case <-ctx.Done():
		return nil
	case <-s.fence.Lost():
		return sched.ErrFenceLost
	}
}

type fenceRig struct {
	*schedRig
	inst                *flakyInst
	ledger              *closeRecLedger
	up                  chan struct{} // one per scheduler that started to run
	built               atomic.Int32
	running, maxRunning atomic.Int32
	done                <-chan error
}

func newFenceRig(t *testing.T) *fenceRig {
	t.Helper()
	r := &fenceRig{
		schedRig: newSchedRig(t, fullEnv),
		inst:     &flakyInst{failed: make(chan struct{}, 1)},
		ledger:   &closeRecLedger{n: new(atomic.Int32)},
		up:       make(chan struct{}, 8),
	}
	r.a.deps.openFence = fenceOpener(r.inst)
	useLedger(r.schedRig, r.ledger)
	r.a.deps.newScheduler = func(
		f store.Fence, _ store.SchedulerLedger, _ store.OpsLedger, _ clock.Calendar, _ clockwork.Clock,
		_ runner.Reconciler, _ runner.GapSyncer, _ []contracts.Job, _ map[string]string, _ runner.ExecIdentityFunc,
	) runner.Scheduler {
		r.built.Add(1)
		return &loopSched{fence: f, r: r}
	}
	return r
}

func (r *fenceRig) run(t *testing.T) {
	t.Helper()
	r.done = r.start()
	r.waitUp(t)
}

func (r *fenceRig) waitUp(t *testing.T) {
	t.Helper()
	select {
	case <-r.up:
	case err := <-r.done:
		t.Fatalf("scheduler ended: %v", err)
	}
}

// retry waits for one failed lock attempt and moves the clock to the next one.
func (r *fenceRig) retry(t *testing.T) {
	t.Helper()
	select {
	case <-r.inst.failed:
	case err := <-r.done:
		t.Fatalf("scheduler ended: %v", err)
	}
	if err := r.fw.BlockUntilContext(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	r.fw.Advance(lockEvery)
}

// untilExit retries until the scheduler ends and returns its error.
func (r *fenceRig) untilExit(t *testing.T) error {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	for tries := 0; ; tries++ {
		if tries > 200 {
			t.Fatalf("still retrying after %d attempts", tries)
		}
		select {
		case err := <-r.done:
			return err
		case <-r.up:
			t.Fatal("a scheduler started without the lock")
		case <-r.inst.failed:
			waited := make(chan error, 1)
			go func() { waited <- r.fw.BlockUntilContext(ctx, 1) }()
			select {
			case err := <-r.done:
				return err
			case err := <-waited:
				if err != nil {
					t.Fatal(err)
				}
				r.fw.Advance(lockEvery)
			}
		}
	}
}

func (r *fenceRig) end(t *testing.T) {
	t.Helper()
	if err := r.stop(t, r.done); err != nil {
		t.Fatalf("stop: %v", err)
	}
}

// The log of 12-25 18:30:10: the database went away for seconds and the process exited with
// "scheduler stopped: the instance fence was lost".
func TestSchedulerReconnectsAfterFenceLost(t *testing.T) {
	// covers: A1
	t.Parallel()
	r := newFenceRig(t)
	r.run(t)
	r.inst.lose(nil, errDBDown, errDBDown, errDBDown)
	for range 3 {
		r.retry(t)
	}
	r.waitUp(t)
	if got := r.ledger.reason.Load(); got != "ordered_stop" {
		t.Fatalf("the interrupted runs were closed as %v, want ordered_stop", got)
	}
	r.end(t)
	log := r.errb.String()
	if !strings.Contains(log, "database lock lost") || !strings.Contains(log, "database lock regained after 15 seconds") {
		t.Fatalf("log %q", log)
	}
	if strings.Contains(log, "sentinel") {
		t.Fatalf("the log holds the connection string: %q", log)
	}
}

func TestNoJobRunsWithoutFence(t *testing.T) {
	// covers: A2
	t.Parallel()
	r := newFenceRig(t)
	r.run(t)
	r.inst.lose(errDBDown)
	for range 4 {
		r.retry(t)
	}
	<-r.inst.failed
	// Nothing runs and nothing was opened to write: one scheduler and one close of running rows, both from the start.
	if r.running.Load() != 0 || r.built.Load() != 1 || r.ledger.calls.Load() != 1 {
		t.Fatalf("running %d, built %d, CloseRunning %d", r.running.Load(), r.built.Load(), r.ledger.calls.Load())
	}
	r.cancel()
	if err := <-r.done; err != nil {
		t.Fatalf("stop while reconnecting: %v", err)
	}
}

func TestReconnectTwiceLeavesOneLoop(t *testing.T) {
	// covers: A6
	t.Parallel()
	r := newFenceRig(t)
	r.run(t)
	for range 2 {
		r.inst.lose(nil, errDBDown)
		r.retry(t)
		r.waitUp(t)
	}
	if r.built.Load() != 3 || r.running.Load() != 1 || r.maxRunning.Load() != 1 {
		t.Fatalf("built %d, running %d, at most %d", r.built.Load(), r.running.Load(), r.maxRunning.Load())
	}
	r.end(t)
}

func TestReconnectGivesUpAfterFiveMinutes(t *testing.T) {
	// covers: A4
	t.Parallel()
	r := newFenceRig(t)
	r.run(t)
	lost := r.fw.Now()
	r.inst.lose(errDBDown)
	err := r.untilExit(t)
	if code := exitCodeOf(err); code != 1 {
		t.Fatalf("err %v, code %d, want 1", err, code)
	}
	if down := r.fw.Since(lost); down < 5*time.Minute || down > 5*time.Minute+lockEvery {
		t.Fatalf("gave up after %s", down)
	}
	if strings.Contains(err.Error(), "sentinel") || strings.Contains(r.errb.String(), "sentinel") {
		t.Fatalf("leak: %v / %q", err, r.errb.String())
	}
}

func TestReconnectExitsWhenAnotherHoldsFence(t *testing.T) {
	// covers: A3
	t.Parallel()
	r := newFenceRig(t)
	r.run(t)
	lost := r.fw.Now()
	r.inst.lose(heldElsewhere{}, errDBDown, errDBDown)
	err := r.untilExit(t)
	if code := exitCodeOf(err); code != 1 || !strings.Contains(err.Error(), "another ot scheduler") {
		t.Fatalf("err %v, code %d", err, code)
	}
	// Two attempts found no database; the 60 seconds count from the first that found the lock held.
	if down := r.fw.Since(lost); down != 2*lockEvery+lockWait {
		t.Fatalf("gave up after %s", down)
	}
}

// The old session of this process may still hold the lock for a while after the database is back.
func TestReconnectWaitsForItsOwnOldSession(t *testing.T) {
	t.Parallel()
	r := newFenceRig(t)
	r.run(t)
	held := make([]error, 12)
	for i := range held {
		held[i] = heldElsewhere{}
	}
	r.inst.lose(nil, held...)
	for range held {
		r.retry(t)
	}
	r.waitUp(t)
	r.end(t)
}

// freePort is a loopback port that was free a moment ago: the scheduler does not say which port it took.
func freePort(t *testing.T) string {
	t.Helper()
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	return port
}

func getHealth(t *testing.T, port string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://127.0.0.1:"+port+"/health", nil)
	if err != nil {
		t.Fatal(err)
	}
	tr := &http.Transport{DisableKeepAlives: true}
	res, err := (&http.Client{Transport: tr}).Do(req)
	if err != nil {
		t.Fatalf("the health port is closed: %v", err)
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, string(body)
}

func TestHealthDuringReconnect(t *testing.T) {
	// covers: A5
	t.Parallel()
	r := newFenceRig(t)
	port, env := freePort(t), r.a.getenv
	r.a.getenv = func(k string) string {
		if k == healthPortEnv {
			return port
		}
		return env(k)
	}
	r.run(t)
	r.inst.lose(errDBDown)
	<-r.inst.failed
	if code, body := getHealth(t, port); code != http.StatusOK || !strings.Contains(body, "reconnecting") {
		t.Fatalf("while reconnecting: %d %q", code, body)
	}
	// Past five minutes the check fails. The next attempt is made to hang, as a dial may: the report of its
	// failure does not fit until the test takes the one put in the channel here.
	r.inst.failed <- struct{}{}
	if err := r.fw.BlockUntilContext(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	r.fw.Advance(5*time.Minute + time.Second)
	if code, body := getHealth(t, port); code != http.StatusServiceUnavailable {
		t.Fatalf("after five minutes: %d %q", code, body)
	}
	r.cancel()
	<-r.inst.failed
	if err := <-r.done; exitCodeOf(err) != 1 {
		t.Fatalf("err %v", err)
	}
}

// The port stays open across a reconnect and answers for the new scheduler.
func TestHealthAfterReconnect(t *testing.T) {
	t.Parallel()
	r := newFenceRig(t)
	port, env := freePort(t), r.a.getenv
	r.a.getenv = func(k string) string {
		if k == healthPortEnv {
			return port
		}
		return env(k)
	}
	r.run(t)
	r.inst.lose(nil)
	r.waitUp(t)
	// fakeSched has no tick, so its own answer is unhealthy; reaching it is what this shows.
	if code, body := getHealth(t, port); code != http.StatusServiceUnavailable || strings.Contains(body, "reconnecting") {
		t.Fatalf("after the reconnect: %d %q", code, body)
	}
	r.end(t)
}

// The database gives the lock back before every store can be opened.
func TestSchedulerReconnectsAfterFenceLostWhenAStoreIsLate(t *testing.T) {
	// covers: A1
	t.Parallel()
	r := newFenceRig(t)
	var opens atomic.Int32
	open := r.a.deps.openLedger
	r.a.deps.openLedger = func(ctx context.Context, dsn string) (store.OpsLedger, error) {
		if opens.Add(1) == 2 {
			return nil, errDBDown
		}
		return open(ctx, dsn)
	}
	r.run(t)
	r.inst.lose(nil)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	waiting := make(chan error, 1)
	go func() { waiting <- r.fw.BlockUntilContext(ctx, 1) }()
	select {
	case err := <-r.done:
		t.Fatalf("scheduler ended: %v", err)
	case err := <-waiting:
		if err != nil {
			t.Fatal(err)
		}
	}
	r.fw.Advance(lockEvery)
	r.waitUp(t)
	r.end(t)
	if strings.Contains(r.errb.String(), "sentinel") {
		t.Fatalf("leak: %q", r.errb.String())
	}
}
