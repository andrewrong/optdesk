package main

import (
	"context"
	"log/slog"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	jobshared "github.com/andrewrong/optdesk/internal/jobs/shared"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
	"github.com/andrewrong/optdesk/internal/store/observation"
)

// The weekly full scan and the account re-capture after a gateway reconnect (R-optdesk-89). The scan checks every
// contract dataset from its contract start against the store and hands the missing keys to the catch-up pass of
// R-optdesk-88 as ordinary requests; the time of the last finished scan is kept in a ledger that outlives the host.

// memScanLedger is the scan ledger in memory; a second host built over the same one is a restart.
type memScanLedger struct {
	mu   sync.Mutex
	at   time.Time
	sets int
}

func (l *memScanLedger) LastScan(context.Context) (time.Time, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.at, nil
}

func (l *memScanLedger) SetLastScan(_ context.Context, at time.Time) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.at = at
	l.sets++
	return nil
}

func (l *memScanLedger) state() (time.Time, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.at, l.sets
}

// scanProbe is an observation store that counts the concurrent View calls and the calls per dataset. The first
// `want` callers wait (by yielding, never by sleeping) until `want` of them are inside, so a pool that is able to
// run `want` workers shows it.
type scanProbe struct {
	observation.Store
	mu       sync.Mutex
	want     int
	arrivals int
	inflight int
	peak     int
	calls    map[string]int
}

func (p *scanProbe) View(ctx context.Context, ds, subject string, from, to completeness.ObservationDay) ([]completeness.Stored, error) {
	p.mu.Lock()
	p.arrivals++
	waits := p.arrivals <= p.want
	p.inflight++
	p.peak = max(p.peak, p.inflight)
	p.calls[ds]++
	p.mu.Unlock()
	for range 1_000_000 {
		p.mu.Lock()
		enough := !waits || p.inflight >= p.want
		p.mu.Unlock()
		if enough {
			break
		}
		runtime.Gosched()
	}
	for range 200 { // stay inside a while, so that a second worker would overlap
		runtime.Gosched()
	}
	p.mu.Lock()
	p.inflight--
	p.mu.Unlock()
	return p.Store.View(ctx, ds, subject, from, to)
}

// scanDay is a Sunday: the default day of the scan, with the sessions of the week before it ended.
var scanDay = ny(8, 10, 0)

// scanRig is a rig over the bars and fx contracts (from 2026-10-05) and the account contract, with every weekday
// stored up to 2026-11-20 but the gaps given: gaps maps a dataset to its subject and the missing days.
type scanOpts struct {
	led      *memScanLedger
	parallel int
	limit    int
	want     int // callers of View that wait for each other, see scanProbe
}

func scanRig(t *testing.T, now time.Time, o scanOpts, gaps map[string][]string) (*cgRig, *scanProbe) {
	t.Helper()
	const start = "2026-10-05"
	cs := []completeness.Contract{barsContract(start, "AAPL"), fxContract(start), accountCaptureContract(start)}
	r := newCGRig(t, now, cs...)
	subjects := map[string]string{"obs.price_bar": "AAPL", "obs.fx_rate": "USDJPY", "account.capture": "daily"}
	for ds, subject := range subjects {
		days := slices.DeleteFunc(cgDays(start, "2026-11-20"), func(d string) bool { return slices.Contains(gaps[ds], d) })
		r.valid(t, ds, subject, days...)
	}
	probe := &scanProbe{Store: r.st, want: o.want, calls: map[string]int{}}
	r.host.setContractPass(contractPass{contracts: cs, calendars: cgCalendars(cs), obs: probe, gaps: r.led,
		sessions: jobshared.UnionCalendar(cgSessions{}), permanentEvery: 72 * time.Hour,
		scanLedger: o.led, scanParallel: max(o.parallel, 1), scanLimit: o.limit})
	return r, probe
}

// scan runs one round of the weekly scan and returns the requests it created.
func scan(t *testing.T, r *cgRig) []jobrequest.Request {
	t.Helper()
	before := len(r.post.requests())
	if err := r.host.weeklyScan(t.Context()); err != nil {
		t.Fatal(err)
	}
	return r.post.requests()[before:]
}

func sortedRequests(rs []jobrequest.Request) []jobrequest.Request {
	out := slices.Clone(rs)
	slices.SortFunc(out, func(a, b jobrequest.Request) int { return strings.Compare(a.JobID+a.Day, b.JobID+b.Day) })
	return out
}

func TestWeeklyScanChecksFromContractStart(t *testing.T) {
	t.Parallel()
	led := &memScanLedger{}
	r, _ := scanRig(t, scanDay, scanOpts{led: led}, map[string][]string{
		"obs.price_bar": {"2026-10-05"}, // the very first day of the contract
		"obs.fx_rate":   {"2026-10-06"},
	})
	got := sortedRequests(scan(t, r))
	wantCGRequests(t, "scan", got, req("bars_refresh", "2026-10-05"), req("fx_refresh", "2026-10-06"))
	if at, _ := led.state(); !at.Equal(scanDay) {
		t.Fatalf("last scan stored as %s, want the finish of the scan %s", at, scanDay)
	}
}

func TestWeeklyScanFeedsIncrementalBackfill(t *testing.T) {
	t.Parallel()
	r, _ := scanRig(t, scanDay, scanOpts{led: &memScanLedger{}}, map[string][]string{
		"obs.price_bar":   {"2026-10-14"},
		"obs.fx_rate":     {"2026-10-14"},
		"account.capture": {"2026-10-14"}, // a past day of a present-only dataset
	})
	// the bars gap has a request that ended ten minutes ago: its backoff (30 minutes) has not passed
	if _, err := r.post.Enqueue(t.Context(), req("bars_refresh", "2026-10-14")); err != nil {
		t.Fatal(err)
	}
	r.post.finishOpen(jobrequest.StateDone, reasonCompleted, nil)
	r.clk.Advance(10 * time.Minute)

	wantCGRequests(t, "scan", scan(t, r), req("fx_refresh", "2026-10-14"))
	open := r.led.open()
	if len(open) != 1 || open[0].DatasetID != "account.capture" || open[0].Day != "2026-10-14" || open[0].Reason != "not_backfillable" {
		t.Fatalf("open gaps %+v, want one not_backfillable gap of account.capture on 2026-10-14", open)
	}
	for _, q := range r.post.requests() {
		if q.Force {
			t.Fatalf("request %+v is forced; the scan makes ordinary requests", q)
		}
	}
}

func TestWeeklyScanNotBeforeWeek(t *testing.T) {
	t.Parallel()
	r, _ := scanRig(t, scanDay, scanOpts{led: &memScanLedger{}}, map[string][]string{"obs.price_bar": {"2026-11-05"}})
	wantCGRequests(t, "first scan", scan(t, r), req("bars_refresh", "2026-11-05"))
	r.post.finishOpen(jobrequest.StateDone, reasonCompleted, nil)

	r.clk.Advance(7*24*time.Hour - time.Minute)
	wantCGRequests(t, "a minute short of a week", scan(t, r))
	r.clk.Advance(time.Minute)
	wantCGRequests(t, "a week after", scan(t, r), req("bars_refresh", "2026-11-05"))
}

func TestWeeklyScanSurvivesRestart(t *testing.T) {
	t.Parallel()
	led := &memScanLedger{}
	gaps := map[string][]string{"obs.price_bar": {"2026-11-05"}}
	first, _ := scanRig(t, scanDay, scanOpts{led: led}, gaps)
	wantCGRequests(t, "first scan", scan(t, first), req("bars_refresh", "2026-11-05"))

	// the process restarts three days later: a new host and an empty request queue over the same ledger
	later, _ := scanRig(t, scanDay.Add(3*24*time.Hour), scanOpts{led: led}, gaps)
	wantCGRequests(t, "after the restart, inside the week", scan(t, later))
	later.clk.Advance(4*24*time.Hour - time.Minute)
	wantCGRequests(t, "a minute short of a week since the first scan", scan(t, later))
	later.clk.Advance(time.Minute)
	wantCGRequests(t, "a week since the first scan, not a week since the restart", scan(t, later), req("bars_refresh", "2026-11-05"))
}

func TestScanSerialByDefault(t *testing.T) {
	t.Parallel()
	a, _ := testApp(t, fullEnv)
	cfg, err := loadConfig(a, true)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.scanParallel != 1 {
		t.Fatalf("scan_parallel default %d, want 1", cfg.scanParallel)
	}
	r, probe := scanRig(t, scanDay, scanOpts{led: &memScanLedger{}, parallel: cfg.scanParallel, want: 1}, nil)
	scan(t, r)
	if probe.peak != 1 {
		t.Fatalf("%d datasets were read at once, want one after the other", probe.peak)
	}
	assertEachDatasetOnce(t, probe)
}

func TestScanParallelBoundedByConfig(t *testing.T) {
	t.Parallel()
	r, probe := scanRig(t, scanDay, scanOpts{led: &memScanLedger{}, parallel: 2, want: 2}, nil)
	scan(t, r)
	if probe.peak != 2 {
		t.Fatalf("%d datasets were read at once, want 2 workers (scan_parallel 2, three datasets)", probe.peak)
	}
	assertEachDatasetOnce(t, probe)
}

func assertEachDatasetOnce(t *testing.T, p *scanProbe) {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, ds := range []string{"obs.price_bar", "obs.fx_rate", "account.capture"} {
		if p.calls[ds] != 1 {
			t.Fatalf("dataset %s was read %d times in one scan, want once (calls %v)", ds, p.calls[ds], p.calls)
		}
	}
}

func TestScanParallelConfigRejectsOutOfRange(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, line string
		want       int
		refused    bool
	}{
		{"one", "OT_SCAN_PARALLEL=1\n", 1, false},
		{"four", "OT_SCAN_PARALLEL=4\n", 4, false},
		{"zero", "OT_SCAN_PARALLEL=0\n", 0, true},
		{"five", "OT_SCAN_PARALLEL=5\n", 0, true},
		{"negative", "OT_SCAN_PARALLEL=-1\n", 0, true},
		{"not a number", "OT_SCAN_PARALLEL=many\n", 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a, _ := testApp(t, fullEnv+tc.line)
			cfg, err := loadConfig(a, true) // what ot scheduler reads before it starts
			if tc.refused {
				if err == nil {
					t.Fatalf("%q accepted as %d", tc.line, cfg.scanParallel)
				}
				if !strings.Contains(strings.ToLower(err.Error()), "scan_parallel") {
					t.Fatalf("error %q does not name the setting", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if cfg.scanParallel != tc.want {
				t.Fatalf("scan_parallel %d, want %d", cfg.scanParallel, tc.want)
			}
		})
	}
}

func TestWeeklyScanResumesAfterCap(t *testing.T) {
	t.Parallel()
	led := &memScanLedger{}
	r, _ := scanRig(t, scanDay, scanOpts{led: led, limit: 1}, map[string][]string{
		"obs.price_bar": {"2026-11-05"},
		"obs.fx_rate":   {"2026-11-05"},
	})
	fill := map[string][2]string{"bars_refresh": {"obs.price_bar", "AAPL"}, "fx_refresh": {"obs.fx_rate", "USDJPY"}}
	var all []jobrequest.Request
	for round := 1; round <= 2; round++ {
		got := scan(t, r)
		if len(got) != 1 {
			t.Fatalf("round %d requested %+v, want exactly one (the cap of the scan is 1)", round, got)
		}
		all = append(all, got...)
		if at, _ := led.state(); round == 1 && !at.IsZero() {
			t.Fatalf("the scan was recorded as finished at %s while it was cut off", at)
		}
		// the request runs and fills its key
		f := fill[got[0].JobID]
		r.valid(t, f[0], f[1], got[0].Day)
		r.post.finishOpen(jobrequest.StateDone, reasonCompleted, nil)
		r.clk.Advance(catchUpEvery) // the next pass, still inside the week
	}
	wantCGRequests(t, "both rounds", sortedRequests(all), req("bars_refresh", "2026-11-05"), req("fx_refresh", "2026-11-05"))
	if at, sets := led.state(); sets != 1 || at.IsZero() {
		t.Fatalf("scan ledger written %d times, last scan %s: want one write once the scan finished", sets, at)
	}
	wantCGRequests(t, "round after the finish", scan(t, r))
}

// reconnectRig has the account contract with today (Friday 2026-11-06) missing, a gateway that is down and the
// gateway pass whose reconnect hook is the console host.
func reconnectRig(t *testing.T, now time.Time) (*cgRig, *fakeHealth, gatewayPasser) {
	t.Helper()
	r := newCGRig(t, now, accountCaptureContract("2026-11-02"))
	r.valid(t, "account.capture", "daily", "2026-11-02", "2026-11-03", "2026-11-04", "2026-11-05")
	fh := &fakeHealth{h: broker.Health{State: "down"}}
	p := &gatewayPass{
		src:         gatewaySource{entries: []gatewayEntry{{alias: "main", socket: "/s/m"}}, dial: fakeDial(map[string]*fakeHealth{"/s/m": fh})},
		n:           &recordingGateways{},
		clk:         r.clk,
		log:         slog.New(slog.DiscardHandler),
		onReconnect: r.host.recaptureAccountToday,
	}
	return r, fh, p
}

func passAt(t *testing.T, p gatewayPasser, fh *fakeHealth, state string) {
	t.Helper()
	fh.h = broker.Health{State: state}
	if _, err := p.pass(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestReconnectRequestsAccountCaptureToday(t *testing.T) {
	t.Parallel()
	r, fh, p := reconnectRig(t, ny(6, 17, 0)) // past the due time of account_capture (16:30)
	passAt(t, p, fh, "down")
	wantCGRequests(t, "while down", r.post.requests())
	passAt(t, p, fh, "up")
	wantCGRequests(t, "after the reconnect", r.post.requests(), req("account_capture", "2026-11-06"))
}

func TestReconnectRequestsOncePerTransition(t *testing.T) {
	t.Parallel()
	r, fh, p := reconnectRig(t, ny(6, 17, 0))
	passAt(t, p, fh, "down")
	passAt(t, p, fh, "up")
	r.post.finishOpen(jobrequest.StateDone, reasonCompleted, nil) // the request ran; the key is still missing
	r.clk.Advance(catchUpBackoffFirst)
	passAt(t, p, fh, "up")
	passAt(t, p, fh, "up")
	wantCGRequests(t, "gateway stayed up", r.post.requests(), req("account_capture", "2026-11-06"))
}

func TestReconnectWithFilledAccountRequestsNothing(t *testing.T) {
	t.Parallel()
	r, fh, p := reconnectRig(t, ny(6, 17, 0))
	r.valid(t, "account.capture", "daily", "2026-11-06")
	passAt(t, p, fh, "down")
	passAt(t, p, fh, "up")
	wantCGRequests(t, "reconnect with today stored", r.post.requests())
}

func TestReconnectBeforeDueTimeRequestsNothing(t *testing.T) {
	t.Parallel()
	r, fh, p := reconnectRig(t, ny(6, 15, 0)) // before 16:30: account_capture will still run today
	passAt(t, p, fh, "down")
	passAt(t, p, fh, "up")
	wantCGRequests(t, "reconnect before the due time", r.post.requests())
}
