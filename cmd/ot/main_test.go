package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/bookrisk"
	"github.com/andrewrong/optdesk/internal/jobs/computefigures"
	"github.com/andrewrong/optdesk/internal/jobs/datacheck"
	"github.com/andrewrong/optdesk/internal/jobs/dividendcapture"
	"github.com/andrewrong/optdesk/internal/jobs/earningsrefresh"
	"github.com/andrewrong/optdesk/internal/jobs/positionmarks"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/sched"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/jonboulle/clockwork"
)

// fakeClock is a clock fixed at one instant.
type fakeClock struct{ t time.Time }

func (c fakeClock) Now() time.Time { return c.t }

var _ clock.Clock = fakeClock{}

// fakeBackfiller records its calls and answers res and err.
type fakeBackfiller struct {
	mu       sync.Mutex
	days     []contracts.Day
	datasets [][]string
	res      runner.BackfillResult
	err      error
}

func (f *fakeBackfiller) Backfill(_ context.Context, day contracts.Day, datasets []string) (runner.BackfillResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.days = append(f.days, day)
	f.datasets = append(f.datasets, datasets)
	res := f.res
	res.Day = day
	return res, f.err
}

func fakeNewBackfiller(f *fakeBackfiller) runner.NewBackfillerWithRuleFunc {
	return func(store.OpsLedger, clock.Calendar, clock.Clock, []contracts.Job, runner.WindowRule) runner.Backfiller {
		return f
	}
}

// testApp builds an app over a real-profile OT_HOME in a temp dir holding envBody as .env.
// It returns the app and the log output.
func testApp(t *testing.T, envBody string) (*app, *bytes.Buffer) {
	t.Helper()
	home := shortTempDir(t)
	if envBody != "" {
		if err := writeFile(home+"/.env", envBody); err != nil {
			t.Fatal(err)
		}
	}
	env := map[string]string{"OT_HOME": home, "OT_ZONE": "UTC"}
	var out, errb bytes.Buffer
	a, err := newApp(func(k string) string { return env[k] }, &out, &errb)
	if err != nil {
		t.Fatal(err)
	}
	a.deps = deps{
		newClock:      func() clock.Clock { return fakeClock{time.Date(2026, 11, 6, 2, 0, 0, 0, time.UTC)} },
		newBackfiller: fakeNewBackfiller(&fakeBackfiller{}),
		// A rig that fakes the constructor of an event job gets a fake instance under the id of each market.
		withEarningsMarket: testEarningsMarket,
		withDividendMarket: testDividendMarket,
	}
	withTestMarkets(&a.deps)
	writeDefaultBook(t, a) // jobs and pages refuse to start without accounts.toml
	return a, &errb
}

// testEarningsMarket and testDividendMarket are the market functions of a rig that fakes the constructor of the job.
var (
	testEarningsMarket = testMarket(earningsrefresh.WithMarket)
	testDividendMarket = testMarket(dividendcapture.WithMarket)
)

// withTestMarkets gives earnings_refresh and the four compute and check jobs the market functions of a rig that fakes their constructors.
func withTestMarkets(d *deps) {
	d.withEarningsMarket = testEarningsMarket
	d.withComputeMarket, d.withMarksMarket = testMarket(computefigures.WithMarket), testMarket(positionmarks.WithMarket)
	d.withBookRiskMarket, d.withDataCheckMarket = testMarket(bookrisk.WithMarket), testMarket(datacheck.WithMarket)
}

// namedScheduledJob is a fake with the scheduler methods of compute_figures, run as the instance of a market.
type namedScheduledJob struct {
	scheduledJob
	id string
}

func (j namedScheduledJob) ID() string { return j.id }

// marketNamedJob is a fake job run as the instance of a market: the id of the market, the rest of the fake.
type marketNamedJob struct {
	contracts.Job
	id string
}

func (j marketNamedJob) ID() string { return j.id }

// scheduledNamedJob is marketNamedJob that keeps the slot of the fake it wraps.
type scheduledNamedJob struct{ marketNamedJob }

func (j scheduledNamedJob) Schedule() (string, string, string, time.Duration) {
	return j.Job.(runner.Scheduled).Schedule()
}

// testMarket is real as long as it accepts the job (one built by its constructor); a fake job becomes marketNamedJob.
func testMarket(inner marketFunc) marketFunc {
	return func(j contracts.Job, m shared.Market) (contracts.Job, error) {
		if out, err := inner(j, m); err == nil {
			return out, nil
		}
		if sj, ok := j.(scheduledJob); ok {
			return namedScheduledJob{scheduledJob: sj, id: m.ID}, nil
		}
		named := marketNamedJob{Job: j, id: m.ID}
		if _, ok := j.(runner.Scheduled); ok {
			return scheduledNamedJob{named}, nil
		}
		return named, nil
	}
}

// shortTempDir is a temp dir removed at cleanup whose name, unlike t.TempDir, leaves out the test name: the IB
// socket under OT_HOME must stay below maxSocketPath bytes, which a long test name under a long TMPDIR passes.
func shortTempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "ot")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func TestDemoProfile(t *testing.T) {
	t.Parallel()
	var read []string
	getenv := func(k string) string {
		read = append(read, k)
		return ""
	}
	var out, errb bytes.Buffer
	a, err := newApp(getenv, &out, &errb)
	if err != nil {
		t.Fatal(err)
	}
	if a.profile.Name != "demo" {
		t.Fatalf("profile %q, want demo", a.profile.Name)
	}
	for _, k := range read {
		if k != "OT_HOME" && k != "OT_PROFILE" {
			t.Errorf("read environment variable %s", k)
		}
	}
	if len(read) == 0 {
		t.Fatal("the profile was not selected from the environment")
	}
}

func TestVersionCommand(t *testing.T) {
	t.Parallel()
	var out, errb bytes.Buffer
	code := run([]string{"version"}, func(string) string { return "" }, &out, &errb)
	if code != 0 || !strings.Contains(out.String(), "ot dev (profile demo)") {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out.String(), errb.String())
	}
}

func TestUnknownCommandIsUsageError(t *testing.T) {
	t.Parallel()
	var out, errb bytes.Buffer
	code := run([]string{"nope"}, func(string) string { return "" }, &out, &errb)
	if code != 2 || !strings.Contains(errb.String(), "version") {
		t.Fatalf("exit %d, stderr %q", code, errb.String())
	}
}

func TestBadProfileStopsStart(t *testing.T) {
	t.Parallel()
	var out, errb bytes.Buffer
	code := run([]string{"version"}, func(k string) string {
		if k == "OT_PROFILE" {
			return "real"
		}
		return ""
	}, &out, &errb)
	if code != 2 || out.Len() != 0 {
		t.Fatalf("exit %d, stdout %q", code, out.String())
	}
}

func writeFile(path, body string) error { return os.WriteFile(path, []byte(body), 0o600) }

func readFile(path string) ([]byte, error) { return os.ReadFile(path) }

// The two commands below exist only in the test binary: one fails with an exitError, one with a plain error.
func init() {
	register("test-exit-75", func(*app, []string) error {
		return fmt.Errorf("outer: %w", &exitError{code: 75, err: errors.New("replaced")})
	})
	register("test-fail", func(*app, []string) error { return errors.New("plain") })
	leakExcluded["test-exit-75"] = "test-only command"
	leakExcluded["test-fail"] = "test-only command"
}

func TestRunHonoursExitCode(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		cmd  string
		want int
	}{{"test-exit-75", 75}, {"test-fail", 1}, {"version", 0}} {
		var out, errb bytes.Buffer
		if code := run([]string{tc.cmd}, func(string) string { return "" }, &out, &errb); code != tc.want {
			t.Errorf("%s: exit %d, want %d", tc.cmd, code, tc.want)
		}
	}
}

// healthSched is a Scheduler whose health surface a test sets.
type healthSched struct {
	held bool
	tick time.Time
}

func (h healthSched) Run(context.Context) error { return nil }
func (h healthSched) LastTick() time.Time       { return h.tick }
func (h healthSched) FenceHeld() bool           { return h.held }

func healthGet(t *testing.T, h http.Handler, method, path string) int {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), method, path, nil))
	return rec.Code
}

func TestSchedulerHealth200WhenFenceHeld(t *testing.T) {
	t.Parallel()
	fw := clockwork.NewFakeClock()
	h := healthHandler(healthSched{held: true, tick: fw.Now()}, fw)
	fw.Advance(59 * time.Second)
	if c := healthGet(t, h, http.MethodGet, "/health"); c != 200 {
		t.Fatalf("status %d", c)
	}
}

func TestSchedulerHealth503WhenTickStale(t *testing.T) {
	t.Parallel()
	fw := clockwork.NewFakeClock()
	s := healthSched{held: true, tick: fw.Now()}
	h := healthHandler(s, fw)
	fw.Advance(60 * time.Second)
	if c := healthGet(t, h, http.MethodGet, "/health"); c != 503 {
		t.Fatalf("stale tick: status %d", c)
	}
	if c := healthGet(t, healthHandler(healthSched{held: false, tick: fw.Now()}, fw), http.MethodGet, "/health"); c != 503 {
		t.Fatalf("fence lost: status %d", c)
	}
}

func TestSchedulerHealthOtherPath404(t *testing.T) {
	t.Parallel()
	fw := clockwork.NewFakeClock()
	h := healthHandler(healthSched{held: true, tick: fw.Now()}, fw)
	if c := healthGet(t, h, http.MethodGet, "/"); c != 404 {
		t.Fatalf("path /: status %d", c)
	}
	if c := healthGet(t, h, http.MethodGet, "/health/x"); c != 404 {
		t.Fatalf("path /health/x: status %d", c)
	}
	for _, m := range []string{http.MethodPost, http.MethodHead, http.MethodDelete} {
		if c := healthGet(t, h, m, "/health"); c != 405 {
			t.Fatalf("%s: status %d", m, c)
		}
	}
}

func TestSchedulerHealth200JustAfterStart(t *testing.T) {
	t.Parallel()
	// A ticker built now reports the instant of construction as its last tick, before its first turn.
	fw := clockwork.NewFakeClock()
	s := sched.New(&fakeFence{lost: make(chan struct{})}, nil, nil, nil, fw, nil, nil, nil, nil, nil)
	if c := healthGet(t, healthHandler(s, fw), http.MethodGet, "/health"); c != 200 {
		t.Fatalf("status %d", c)
	}
}

func TestSchedulerHealthBindsLoopback(t *testing.T) {
	t.Parallel()
	addr, err := healthAddr(func(string) string { return "" })
	if err != nil || addr != "127.0.0.1:8765" {
		t.Fatalf("default address %q, err %v", addr, err)
	}
	ln, err := listenHealth(func(k string) string {
		if k == healthPortEnv {
			return "0"
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	ta, ok := ln.Addr().(*net.TCPAddr)
	if !ok || !ta.IP.Equal(net.IPv4(127, 0, 0, 1)) || ta.Port == 0 {
		t.Fatalf("listener %v", ln.Addr())
	}
}

func TestExecIdentityIsStable(t *testing.T) {
	t.Parallel()
	a, err := execIdentity()
	b, err2 := execIdentity()
	if err != nil || err2 != nil || a == "" || a != b {
		t.Fatalf("identity %q %q, errs %v %v", a, b, err, err2)
	}
}

// jobEarningsRefreshJP is the id of the Tokyo instance of earnings_refresh.
const jobEarningsRefreshJP = "earnings_refresh_jp"

// allUSJobs are the ids of the jobs of the US side, in id order.
var allUSJobs = []string{jobCalendarRefresh, jobComputeFigures, jobComputeFiguresJP, jobEarningsRefresh, jobEarningsRefreshJP,
	jobFredSeries, jobOptionEod, jobOptionEodIndex, jobQuoteSnapshot, "spot_refresh_jp", "spot_refresh_us"}

// jobComputeFiguresJP is the id of the Tokyo instance of compute_figures.
const jobComputeFiguresJP = "compute_figures_jp"
