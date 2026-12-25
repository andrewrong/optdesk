package main

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	jobshared "github.com/andrewrong/optdesk/internal/jobs/shared"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner/sched"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
	"github.com/andrewrong/optdesk/internal/store/observationmem"
	"github.com/jonboulle/clockwork"
)

// The gap pass of contract datasets (docs/design/auto-catch-up.md, R-optdesk-88): the store decides what is missing,
// a request is an ordinary console request, and the retry timing comes from the earlier requests of the same
// (job, day).

// cgPoster is a request queue in memory: Enqueue keeps an open request of the same job, day and force, as the
// store does, and Recent gives the rows newest first.
type cgPoster struct {
	mu   sync.Mutex
	clk  clockwork.Clock
	rows []jobrequest.Row // oldest first
	next int64
}

func (p *cgPoster) Recent(_ context.Context, limit int) ([]jobrequest.Row, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := slices.Clone(p.rows)
	slices.Reverse(out)
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (p *cgPoster) Get(_ context.Context, id int64) (jobrequest.Row, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, r := range p.rows {
		if r.ID == id {
			return r, true, nil
		}
	}
	return jobrequest.Row{}, false, nil
}

func (p *cgPoster) Close() error                          { return nil }
func (p *cgPoster) Withdraw(context.Context, int64) error { return nil }

func (p *cgPoster) Enqueue(_ context.Context, r jobrequest.Request) (jobrequest.Enqueued, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, o := range p.rows {
		if sameRequest(o.Request, r) && (o.State == jobrequest.StateQueued || o.State == jobrequest.StateRunning) {
			return jobrequest.Enqueued{Row: o, Outcome: jobrequest.EnqueueExisting}, nil
		}
	}
	p.next++
	row := jobrequest.Row{ID: p.next, Request: r, RequestedAt: p.clk.Now(), State: jobrequest.StateQueued}
	p.rows = append(p.rows, row)
	return jobrequest.Enqueued{Row: row, Outcome: jobrequest.EnqueueCreated}, nil
}

// finishOpen ends every open request at the clock, as the console host does after the run.
func (p *cgPoster) finishOpen(state jobrequest.State, reason string, lines []jobrequest.KeyLine) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i, r := range p.rows {
		if r.State == jobrequest.StateQueued || r.State == jobrequest.StateRunning {
			p.rows[i].State, p.rows[i].Reason, p.rows[i].Lines = state, reason, lines
			p.rows[i].StartedAt, p.rows[i].FinishedAt = p.clk.Now(), p.clk.Now()
		}
	}
}

func (p *cgPoster) requests() []jobrequest.Request {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]jobrequest.Request, 0, len(p.rows))
	for _, r := range p.rows {
		out = append(out, r.Request)
	}
	return out
}

// cgLedger keeps every gap record ops.job_gap would hold, cleared ones included, so a second record shows.
type cgLedger struct {
	store.SchedulerLedger
	mu   sync.Mutex
	clk  clockwork.Clock
	recs []store.Gap
}

func sameGap(a, b store.Gap) bool {
	return a.JobID == b.JobID && a.DatasetID == b.DatasetID && a.Day == b.Day
}

func (l *cgLedger) PutGap(_ context.Context, g store.Gap) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i, o := range l.recs {
		if o.ClearedAt.IsZero() && sameGap(o, g) {
			l.recs[i].Reason = g.Reason
			return nil
		}
	}
	g.FirstSeenAt = l.clk.Now()
	l.recs = append(l.recs, g)
	return nil
}

func (l *cgLedger) ClearGap(_ context.Context, g store.Gap) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i, o := range l.recs {
		if o.ClearedAt.IsZero() && sameGap(o, g) {
			l.recs[i].ClearedAt = l.clk.Now()
		}
	}
	return nil
}

func (l *cgLedger) Status(context.Context) (store.SchedulerStatus, error) {
	return store.SchedulerStatus{Gaps: l.open()}, nil
}

func (l *cgLedger) open() []store.Gap {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []store.Gap
	for _, g := range l.recs {
		if g.ClearedAt.IsZero() {
			out = append(out, g)
		}
	}
	return out
}

func (l *cgLedger) of(dataset string, day contracts.Day) []store.Gap {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []store.Gap
	for _, g := range l.recs {
		if g.DatasetID == dataset && g.Day == day {
			out = append(out, g)
		}
	}
	return out
}

// cgOps is the run ledger the real gap syncer reads: runs, present marks and windows.
type cgOps struct {
	store.OpsLedger
	mu      sync.Mutex
	runs    map[contracts.Day][]store.Run
	present map[contracts.Day]map[contracts.ExpectedKey]store.PresentStatus
	windows map[string]time.Time
}

func newCGOps() *cgOps {
	return &cgOps{runs: map[contracts.Day][]store.Run{}, present: map[contracts.Day]map[contracts.ExpectedKey]store.PresentStatus{},
		windows: map[string]time.Time{}}
}

func (o *cgOps) Runs(_ context.Context, day contracts.Day) ([]store.Run, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Clone(o.runs[day]), nil
}

func (o *cgOps) Present(_ context.Context, day contracts.Day) (map[contracts.ExpectedKey]store.PresentStatus, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := map[contracts.ExpectedKey]store.PresentStatus{}
	maps.Copy(out, o.present[day])
	return out, nil
}

func (o *cgOps) Window(_ context.Context, id string, day contracts.Day) (store.Window, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if c, ok := o.windows[id]; ok {
		return store.Window{DatasetID: id, Day: day, CloseAt: c}, nil
	}
	return store.Window{}, dryKindErr(contracts.NoValue)
}

// cgSessions is the session calendar of the pass: every weekday a session from 09:30 to 16:00 New York (EST).
type cgSessions struct{}

func (cgSessions) Session(_ context.Context, id string, day contracts.Day) (clock.Session, error) {
	t, err := time.Parse(time.DateOnly, string(day))
	if err != nil {
		return clock.Session{}, err
	}
	s := clock.Session{CalendarID: id, Day: day}
	if t.Weekday() == time.Saturday || t.Weekday() == time.Sunday {
		return s, nil
	}
	s.IsSession = true
	s.OpenAt = t.Add(14*time.Hour + 30*time.Minute)
	s.CloseAt = t.Add(21 * time.Hour)
	return s, nil
}

func (c cgSessions) NextSession(ctx context.Context, id string, day contracts.Day) (clock.Session, error) {
	t, err := time.Parse(time.DateOnly, string(day))
	if err != nil {
		return clock.Session{}, err
	}
	for {
		t = t.AddDate(0, 0, 1)
		s, err := c.Session(ctx, id, contracts.Day(t.Format(time.DateOnly)))
		if err != nil || s.IsSession {
			return s, err
		}
	}
}

// ny is a New York wall time of November 2026 (EST, UTC-5) in UTC.
func ny(day, hour, minute int) time.Time {
	return time.Date(2026, time.November, day, hour+5, minute, 0, 0, time.UTC)
}

func barsContract(start string, subjects ...string) completeness.Contract {
	return completeness.Contract{
		Dataset: "obs.price_bar", Currency: completeness.USD, Scope: completeness.ScopeMarket, Zone: completeness.ZoneDisplay,
		Expected: completeness.Expected{Calendar: completeness.WeekdayCalendar{}, Frequency: completeness.Daily,
			Start: completeness.ObservationDay(start), Subjects: cgSubjects(subjects)},
		Fetch: completeness.Fetch{Source: "ibkr", Backfillable: true},
		Class: completeness.ClassBars,
	}
}

// cgCalendars are the session calendar ids of the contracts as the wiring records them: the union for the exchange
// rate, the default for the rest.
func cgCalendars(cs []completeness.Contract) []string {
	ids := make([]string, len(cs))
	for i, c := range cs {
		if c.Dataset == "obs.fx_rate" {
			ids[i] = fxCalendarID()
		}
	}
	return ids
}

func fxContract(start string) completeness.Contract {
	return completeness.Contract{
		Dataset: "obs.fx_rate", Currency: completeness.JPY, Scope: completeness.ScopeMarket, Zone: completeness.ZoneDisplay,
		Expected: completeness.Expected{Calendar: completeness.WeekdayCalendar{}, Frequency: completeness.Daily,
			Start: completeness.ObservationDay(start), Subjects: cgSubjects([]string{"USDJPY"})},
		Fetch: completeness.Fetch{Source: "ibkr_midpoint", Backfillable: true},
		Class: completeness.ClassBars,
	}
}

func accountCaptureContract(start string) completeness.Contract {
	return completeness.Contract{
		Dataset: "account.capture", Currency: completeness.USD, Scope: completeness.ScopeHousehold, Zone: completeness.ZoneDisplay,
		Expected: completeness.Expected{Calendar: completeness.WeekdayCalendar{}, Frequency: completeness.Daily,
			Start: completeness.ObservationDay(start), Subjects: cgSubjects([]string{"daily"})},
		Fetch: completeness.Fetch{Source: "ibkr_gateway", Backfillable: false},
		Class: completeness.ClassGatewaySnap,
	}
}

func cgSubjects(ids []string) []completeness.Subject {
	out := make([]completeness.Subject, 0, len(ids))
	for _, id := range ids {
		out = append(out, completeness.Subject{ID: id})
	}
	return out
}

// cgDays lists the weekdays in [from, to].
func cgDays(from, to string) []string {
	var out []string
	for _, d := range (completeness.WeekdayCalendar{}).Sessions(completeness.ObservationDay(from), completeness.ObservationDay(to)) {
		out = append(out, string(d))
	}
	return out
}

type cgRig struct {
	host *consoleHost
	post *cgPoster
	led  *cgLedger
	st   *observationmem.Memory
	clk  *clockwork.FakeClock
	cs   []completeness.Contract
}

func newCGRig(t *testing.T, now time.Time, cs ...completeness.Contract) *cgRig {
	t.Helper()
	clk := clockwork.NewFakeClockAt(now)
	post := &cgPoster{clk: clk}
	led := &cgLedger{clk: clk}
	st := observationmem.NewMemory(nil)
	h := newConsoleHost(&jcQueue{log: &jcLog{}}, &jcLog{}, nil, clk, slog.New(slog.DiscardHandler), post,
		cuCoverage{days: cuDays})
	h.setContractPass(contractPass{contracts: cs, calendars: cgCalendars(cs), obs: st, gaps: led,
		sessions: jobshared.UnionCalendar(cgSessions{}), permanentEvery: 72 * time.Hour})
	return &cgRig{host: h, post: post, led: led, st: st, clk: clk, cs: cs}
}

// write stores one row per day of the subject from source with the status; an ok row holds a value.
func (r *cgRig) write(t *testing.T, dataset, subject string, source completeness.Source, status completeness.Status, days ...string) {
	t.Helper()
	var rows []completeness.Stored
	for _, d := range days {
		s := completeness.Stored{Key: completeness.Key{Dataset: dataset, Subject: subject, Day: completeness.ObservationDay(d)},
			Source: source, FetchedAt: r.clk.Now(), Status: status}
		if status == completeness.StatusOK {
			s.Value = "101.25"
		}
		rows = append(rows, s)
	}
	if err := r.st.WriteRaw(t.Context(), rows); err != nil {
		t.Fatal(err)
	}
}

func (r *cgRig) valid(t *testing.T, dataset, subject string, days ...string) {
	t.Helper()
	r.write(t, dataset, subject, "ibkr", completeness.StatusOK, days...)
}

// pass runs one catch-up pass and returns the requests it created.
func (r *cgRig) pass(t *testing.T) []jobrequest.Request {
	t.Helper()
	before := len(r.post.requests())
	if _, err := r.host.catchUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	return r.post.requests()[before:]
}

func req(job, day string) jobrequest.Request { return jobrequest.Request{JobID: job, Day: day} }

func wantCGRequests(t *testing.T, when string, got []jobrequest.Request, want ...jobrequest.Request) {
	t.Helper()
	if len(want) == 0 {
		want = []jobrequest.Request{}
	}
	if got == nil {
		got = []jobrequest.Request{}
	}
	// job, day, force and scope only: the named subjects have their own tests
	same := func(a, b jobrequest.Request) bool {
		a.Subjects, b.Subjects = nil, nil
		return sameRequest(a, b)
	}
	if !slices.EqualFunc(got, want, same) {
		t.Fatalf("%s: requested %+v, want %+v", when, got, want)
	}
}

func TestCatchUpRequestsOnlyMissingKeys(t *testing.T) {
	t.Parallel()
	r := newCGRig(t, postNow, barsContract("2026-11-02", "AAPL", "MSFT"), fxContract("2026-11-02"))
	r.valid(t, "obs.price_bar", "AAPL", cgDays("2026-11-02", "2026-11-05")...)
	r.valid(t, "obs.price_bar", "MSFT", "2026-11-02", "2026-11-03", "2026-11-05")
	// an attempt that returned nothing is no value: the key is still missing
	r.write(t, "obs.price_bar", "MSFT", "ibkr", completeness.StatusMissing, "2026-11-04")
	// a valid row of another source completes its key
	r.valid(t, "obs.fx_rate", "USDJPY", "2026-11-02", "2026-11-03", "2026-11-05")
	r.write(t, "obs.fx_rate", "USDJPY", "fred_h10", completeness.StatusOK, "2026-11-04")

	wantCGRequests(t, "pass", r.pass(t), req("bars_refresh", "2026-11-04"))
}

func TestCatchUpDoesNotWaitForWindowClose(t *testing.T) {
	t.Parallel()
	r := newCGRig(t, ny(5, 15, 59), barsContract("2026-11-02", "AAPL"))
	r.valid(t, "obs.price_bar", "AAPL", cgDays("2026-11-02", "2026-11-04")...)
	wantCGRequests(t, "before the close of the session", r.pass(t))

	// 16:05: the session has ended; the window of bars_refresh (close + 10 min) has not even opened.
	r.clk.Advance(6 * time.Minute)
	wantCGRequests(t, "after the close of the session", r.pass(t), req("bars_refresh", "2026-11-05"))
}

// backoffRig has one gap that no request fills: MSFT on 11-04, every other day stored up to 11-13.
func backoffRig(t *testing.T) *cgRig {
	t.Helper()
	r := newCGRig(t, ny(6, 7, 0), barsContract("2026-11-02", "MSFT"))
	days := slices.DeleteFunc(cgDays("2026-11-02", "2026-11-13"), func(d string) bool { return d == "2026-11-04" })
	r.valid(t, "obs.price_bar", "MSFT", days...)
	return r
}

// stepRequests advances the clock by each wait in turn, runs a pass and ends its requests done with the gap still
// there; it fails when a pass one minute before the wait requests anything or the pass at the wait requests nothing.
func stepRequests(t *testing.T, r *cgRig, waits ...time.Duration) {
	t.Helper()
	want := req("bars_refresh", "2026-11-04")
	wantCGRequests(t, "first pass", r.pass(t), want)
	r.post.finishOpen(jobrequest.StateDone, reasonCompleted, nil)
	for i, w := range waits {
		r.clk.Advance(w - time.Minute)
		wantCGRequests(t, "a minute before wait "+w.String(), r.pass(t))
		r.clk.Advance(time.Minute)
		wantCGRequests(t, fmt.Sprintf("request %d after waiting %s", i+2, w), r.pass(t), want)
		r.post.finishOpen(jobrequest.StateDone, reasonCompleted, nil)
	}
}

func TestCatchUpBackoffDoubles(t *testing.T) {
	t.Parallel()
	stepRequests(t, backoffRig(t), 30*time.Minute, time.Hour, 2*time.Hour, 4*time.Hour)
}

func TestCatchUpBackoffCapsAtSixHours(t *testing.T) {
	t.Parallel()
	stepRequests(t, backoffRig(t), 30*time.Minute, time.Hour, 2*time.Hour, 4*time.Hour, 6*time.Hour, 6*time.Hour)
}

func TestCatchUpPermanentWaitsLongInterval(t *testing.T) {
	t.Parallel()
	r := backoffRig(t)
	want := req("bars_refresh", "2026-11-04")
	wantCGRequests(t, "first pass", r.pass(t), want)
	r.post.finishOpen(jobrequest.StateDone, reasonCompleted, []jobrequest.KeyLine{{Dataset: "obs.price_bar", Subject: "MSFT",
		Group: "ran", Status: "done", ErrorCode: string(contracts.Permanent)}})
	for _, w := range []time.Duration{30 * time.Minute, 6 * time.Hour, 24 * time.Hour, 72*time.Hour - time.Minute} {
		r.clk.Advance(w - (r.clk.Now().Sub(ny(6, 7, 0))))
		wantCGRequests(t, "permanent error, "+w.String()+" later", r.pass(t))
	}
	r.clk.Advance(time.Minute)
	wantCGRequests(t, "permanent error, 72h later", r.pass(t), want)
}

func TestCatchUpConfigRejectsShortPermanentInterval(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, line string
		want       time.Duration
		refused    bool
	}{
		{"default", "", 72 * time.Hour, false},
		{"set", "OT_CATCH_UP_PERMANENT_EVERY=96h\n", 96 * time.Hour, false},
		{"one hour", "OT_CATCH_UP_PERMANENT_EVERY=1h\n", time.Hour, false},
		{"below one hour", "OT_CATCH_UP_PERMANENT_EVERY=59m\n", 0, true},
		{"zero", "OT_CATCH_UP_PERMANENT_EVERY=0s\n", 0, true},
		{"not a duration", "OT_CATCH_UP_PERMANENT_EVERY=three days\n", 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a, _ := testApp(t, fullEnv+tc.line)
			cfg, err := loadConfig(a, true) // what ot scheduler reads before it starts
			if tc.refused {
				if err == nil {
					t.Fatalf("%q accepted as %s", tc.line, cfg.catchUpPermanentEvery)
				}
				if !strings.Contains(strings.ToLower(err.Error()), "catch_up_permanent_every") {
					t.Fatalf("error %q does not name the setting", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if cfg.catchUpPermanentEvery != tc.want {
				t.Fatalf("catch_up_permanent_every %s, want %s", cfg.catchUpPermanentEvery, tc.want)
			}
		})
	}
}

// accountRig has the present-only account.capture contract with the past day 11-04 missing.
func accountRig(t *testing.T) *cgRig {
	t.Helper()
	r := newCGRig(t, postNow, accountCaptureContract("2026-11-02"))
	r.write(t, "account.capture", "daily", "ibkr_gateway", completeness.StatusOK, "2026-11-02", "2026-11-03", "2026-11-05")
	return r
}

func TestPresentOnlyPastGapNotRequested(t *testing.T) {
	t.Parallel()
	r := accountRig(t)
	wantCGRequests(t, "pass", r.pass(t))
	got := r.led.open()
	if len(got) != 1 || got[0].DatasetID != "account.capture" || got[0].Day != "2026-11-04" || got[0].Reason != "not_backfillable" {
		t.Fatalf("open gaps %+v, want one not_backfillable gap of account.capture on 2026-11-04", got)
	}
}

func TestNotBackfillableGapRecordedOnce(t *testing.T) {
	t.Parallel()
	r := accountRig(t)
	syn := sched.NewKeyGapSyncer(newCGOps(), r.led, r.clk)
	sched.WithGapReader(syn, gapReaderOf(r.st, r.cs))
	wantCGRequests(t, "first pass", r.pass(t))
	if err := syn.SyncKeys(t.Context(), "2026-11-04"); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(catchUpEvery)
	wantCGRequests(t, "second pass", r.pass(t))
	r.clk.Advance(24 * time.Hour)
	wantCGRequests(t, "next day", r.pass(t))
	recs := r.led.of("account.capture", "2026-11-04")
	if len(recs) != 1 || recs[0].Reason != "not_backfillable" || !recs[0].ClearedAt.IsZero() {
		t.Fatalf("gap records %+v, want one open not_backfillable record", recs)
	}
}

func TestFilledKeyClosesJobGap(t *testing.T) {
	t.Parallel()
	const day = contracts.Day("2026-11-04")
	r := newCGRig(t, postNow, barsContract("2026-11-02", "AAPL", "MSFT"))
	r.valid(t, "obs.price_bar", "AAPL", cgDays("2026-11-02", "2026-11-05")...)
	r.valid(t, "obs.price_bar", "MSFT", "2026-11-02", "2026-11-03", "2026-11-05")
	key := contracts.ExpectedKey{DatasetID: "obs.price_bar", SubjectKey: "MSFT"}
	ops := newCGOps()
	ops.windows["obs.price_bar"] = ny(4, 19, 0)
	ops.runs[day] = []store.Run{{ID: "r1", Day: day, Key: key, Status: store.RunDone, ErrorCode: string(contracts.Retryable)}}
	syn := sched.NewKeyGapSyncer(ops, r.led, r.clk)
	sched.WithGapReader(syn, gapReaderOf(r.st, r.cs))
	if err := syn.SyncKeys(t.Context(), day); err != nil {
		t.Fatal(err)
	}
	if got := r.led.open(); len(got) != 1 || got[0].DatasetID != "obs.price_bar" || got[0].Day != day {
		t.Fatalf("open gaps %+v, want the expired gap of obs.price_bar on %s", got, day)
	}

	wantCGRequests(t, "pass", r.pass(t), req("bars_refresh", string(day)))

	// the request runs: bars_refresh stores the bar and the runner records the run and the mark
	r.clk.Advance(10 * time.Minute)
	r.valid(t, "obs.price_bar", "MSFT", string(day))
	ops.mu.Lock()
	ops.runs[day] = append(ops.runs[day], store.Run{ID: "r2", Day: day, Key: key, Status: store.RunDone})
	ops.present[day] = map[contracts.ExpectedKey]store.PresentStatus{key: store.StatusPresent}
	ops.mu.Unlock()
	r.post.finishOpen(jobrequest.StateDone, reasonCompleted, nil)
	if err := syn.SyncKeys(t.Context(), day); err != nil {
		t.Fatal(err)
	}
	if got := r.led.open(); len(got) != 0 {
		t.Fatalf("open gaps %+v after the key was filled", got)
	}
	r.clk.Advance(time.Hour)
	wantCGRequests(t, "pass after the fill", r.pass(t))
}

// abandonedRig has MSFT on 10-29 past its lag with source_absent evidence, and NVDA on 10-28 past its lag with
// only an empty answer; everything else is stored up to 11-05.
func abandonedRig(t *testing.T) *cgRig {
	t.Helper()
	r := newCGRig(t, postNow, barsContract("2026-10-26", "AAPL", "MSFT", "NVDA"))
	all := cgDays("2026-10-26", "2026-11-05")
	r.valid(t, "obs.price_bar", "AAPL", all...)
	r.valid(t, "obs.price_bar", "MSFT", slices.DeleteFunc(slices.Clone(all), func(d string) bool { return d == "2026-10-29" })...)
	r.valid(t, "obs.price_bar", "NVDA", slices.DeleteFunc(slices.Clone(all), func(d string) bool { return d == "2026-10-28" })...)
	absent := completeness.Stored{Key: completeness.Key{Dataset: "obs.price_bar", Subject: "MSFT", Day: "2026-10-29"}, Source: "ibkr",
		FetchedAt: r.clk.Now(), Status: completeness.StatusSourceAbsent, Evidence: &completeness.Evidence{Source: "ibkr", From: "2026-10-26", To: "2026-10-30"}}
	if err := r.st.WriteRaw(t.Context(), []completeness.Stored{absent}); err != nil {
		t.Fatal(err)
	}
	r.write(t, "obs.price_bar", "NVDA", "ibkr", completeness.StatusMissing, "2026-10-28")
	return r
}

func TestAbandonedGapNotRequested(t *testing.T) {
	t.Parallel()
	r := abandonedRig(t)
	// the abandoned day is newer, yet only the overdue day is asked for
	wantCGRequests(t, "pass", r.pass(t), req("bars_refresh", "2026-10-28"))
}

func TestLaterValueRemovesAbandonedGap(t *testing.T) {
	t.Parallel()
	r := abandonedRig(t)
	r.valid(t, "obs.price_bar", "NVDA", "2026-10-28")
	wantCGRequests(t, "pass with only the abandoned gap", r.pass(t))
	pages := pageGapReader(r.st, r.cs)
	res, ok, err := pages.Dataset(t.Context(), "obs.price_bar", "2026-10-26", "2026-11-05")
	if err != nil || !ok {
		t.Fatalf("gap read: ok %v err %v", ok, err)
	}
	if len(res.Gaps) != 1 || res.Gaps[0].Key.Subject != "MSFT" || res.Gaps[0].State != completeness.GapAbandoned {
		t.Fatalf("gaps %+v, want the abandoned gap of MSFT", res.Gaps)
	}

	r.clk.Advance(time.Hour)
	r.write(t, "obs.price_bar", "MSFT", "yfinance", completeness.StatusOK, "2026-10-29")
	wantCGRequests(t, "pass after the value appeared", r.pass(t))
	res, _, err = pages.Dataset(t.Context(), "obs.price_bar", "2026-10-26", "2026-11-05")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Gaps) != 0 {
		t.Fatalf("gaps %+v after a valid value appeared", res.Gaps)
	}
}

// covers: A2
func TestCatchupDispatchesEveryGapDay(t *testing.T) {
	t.Parallel()
	r := newCGRig(t, postNow, barsContract("2026-11-02", "AAPL"))
	r.valid(t, "obs.price_bar", "AAPL", "2026-11-02")

	wantCGRequests(t, "three gap days", r.pass(t),
		req("bars_refresh", "2026-11-03"), req("bars_refresh", "2026-11-04"), req("bars_refresh", "2026-11-05"))
}

// covers: A6
func TestCatchupLogsCounts(t *testing.T) {
	t.Parallel()
	r := newCGRig(t, postNow, barsContract("2026-11-02", "AAPL"), fxContract("2026-11-02"))
	r.valid(t, "obs.price_bar", "AAPL", "2026-11-02")
	r.valid(t, "obs.fx_rate", "USDJPY", cgDays("2026-11-02", "2026-11-05")...)
	var out strings.Builder
	r.host.log = slog.New(slog.NewTextHandler(&out, nil))

	r.host.catchUpPass(t.Context())

	var lines []string
	for l := range strings.SplitSeq(out.String(), "\n") {
		if strings.Contains(l, "level=INFO") && strings.Contains(l, "dataset=") {
			lines = append(lines, l)
		}
	}
	want := map[string][3]string{"obs.price_bar": {"3", "3", "0"}, "obs.fx_rate": {"0", "0", "0"}}
	for ds, c := range want {
		i := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "dataset="+ds+" ") })
		if i < 0 {
			t.Fatalf("no INFO line for %s in %q", ds, out.String())
		}
		for _, kv := range []string{"missing_days=" + c[0], "dispatched=" + c[1], "left=" + c[2]} {
			if !strings.Contains(lines[i], kv) {
				t.Errorf("line %q lacks %s", lines[i], kv)
			}
		}
	}
}

// cgMarketSessions is cgSessions with XTKS on its own hours: a weekday session closes 06:30 UTC (15:30 Tokyo).
type cgMarketSessions struct{ cgSessions }

func (c cgMarketSessions) Session(ctx context.Context, id string, day contracts.Day) (clock.Session, error) {
	s, err := c.cgSessions.Session(ctx, id, day)
	if err != nil || id != "XTKS" || !s.IsSession {
		return s, err
	}
	t, _ := time.Parse(time.DateOnly, string(day))
	s.OpenAt, s.CloseAt = t.Add(30*time.Minute), t.Add(6*time.Hour+30*time.Minute)
	return s, nil
}

// covers: A5
func TestCatchupLastEndedPerCalendar(t *testing.T) {
	t.Parallel()
	// Thursday 2026-11-05 10:00 UTC: Tokyo closed 06:30 UTC, New York opens at 14:30 UTC.
	now := time.Date(2026, time.November, 5, 10, 0, 0, 0, time.UTC)
	r := newCGRig(t, now, barsContract("2026-11-02", "AAPL"), barsContract("2026-11-02", "7203"))
	p := *r.host.contractPassOf()
	p.calendars = []string{"XNYS", "XTKS"}
	p.sessions = jobshared.UnionCalendar(cgMarketSessions{})
	r.host.setContractPass(p)
	r.valid(t, "obs.price_bar", "AAPL", cgDays("2026-11-02", "2026-11-04")...)
	r.valid(t, "obs.price_bar", "7203", cgDays("2026-11-02", "2026-11-04")...)

	// 7203 lacks 11-05, a session of its market that has ended; AAPL's 11-05 session has not. The request goes to the
	// instance of the market of the gap.
	wantCGRequests(t, "pass", r.pass(t), req("bars_refresh_jp", "2026-11-05"))
}
