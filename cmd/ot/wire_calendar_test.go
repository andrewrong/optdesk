package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"
	"google.golang.org/grpc"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/clock/calendar"
	"github.com/andrewrong/optdesk/internal/contracts"
	pb "github.com/andrewrong/optdesk/internal/contracts/genpb"
	"github.com/andrewrong/optdesk/internal/jobs/calendarrefresh"
)

// fakeCalendarServer is the CalendarService of pyside: every day Monday to Friday is a session of 14:30-21:00Z.
type fakeCalendarServer struct {
	pb.UnimplementedCalendarServiceServer
	mu    sync.Mutex
	calls int
	asked []string
}

func (s *fakeCalendarServer) SessionDays(_ context.Context, r *pb.SessionDaysRequest) (*pb.SessionDaysResponse, error) {
	s.mu.Lock()
	s.calls++
	s.asked = append(s.asked, r.GetCalendarId()+" "+r.GetFromDay()+" "+r.GetToDay())
	s.mu.Unlock()
	first, _ := time.Parse(time.DateOnly, r.GetFromDay())
	last, _ := time.Parse(time.DateOnly, r.GetToDay())
	resp := &pb.SessionDaysResponse{GeneratorVersion: "1"}
	for d := first; !d.After(last); d = d.AddDate(0, 0, 1) {
		row := &pb.SessionDay{CalendarId: r.GetCalendarId(), Day: d.Format(time.DateOnly),
			OpenAt: d.Format("2006-01-02") + "T00:00:00Z", CloseAt: d.Format("2006-01-02") + "T00:00:00Z"}
		if wd := d.Weekday(); wd != time.Saturday && wd != time.Sunday {
			row.IsSession = true
			row.OpenAt, row.CloseAt = d.Format("2006-01-02")+"T14:30:00Z", d.Format("2006-01-02")+"T21:00:00Z"
		}
		resp.Days = append(resp.Days, row)
	}
	return resp, nil
}

func serveCalendar(t *testing.T) (string, *fakeCalendarServer) {
	t.Helper()
	sock := filepath.Join(shortTempDir(t), "p.sock")
	lis, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeCalendarServer{}
	srv := grpc.NewServer()
	pb.RegisterCalendarServiceServer(srv, fake)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	return sock, fake
}

// memSessionDays is the loader store in memory.
type memSessionDays struct {
	mu   sync.Mutex
	rows map[string]contracts.SessionDay
}

func (m *memSessionDays) SessionDays(_ context.Context, id string, from, to contracts.Day) ([]contracts.SessionDay, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []contracts.SessionDay
	for d := mustDay(string(from)); !d.After(mustDay(string(to))); d = d.AddDate(0, 0, 1) {
		if r, ok := m.rows[id+d.Format(time.DateOnly)]; ok {
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *memSessionDays) UpsertSessionDays(_ context.Context, rows []contracts.SessionDay) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range rows {
		m.rows[r.CalendarID+r.SessionDay.Format(time.DateOnly)] = r
	}
	return nil
}

func (m *memSessionDays) Close() error { return nil }

func mustDay(s string) time.Time {
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return d
}

// calendarFactory is the factory of the real wiring of calendar_refresh (real source and job, in-memory store)
// over the socket; the working directory of the test holds no pyside directory.
func calendarFactory(t *testing.T, socket string, st *memSessionDays) jobFactory {
	t.Helper()
	d := deps{newCalendarSource: newCalendarSource, newCalendarRefresh: calendarrefresh.New, newDiffer: calendar.NewDiffer}
	return jobFactory{d: d, clk: fakeClock{time.Date(2026, 11, 6, 2, 0, 0, 0, time.UTC)}, loader: st,
		project: t.TempDir(), calendarSocket: socket,
		log: slog.New(slog.DiscardHandler)}
}

func newMemSessionDays() *memSessionDays {
	return &memSessionDays{rows: map[string]contracts.SessionDay{}}
}

func TestCalendarRefreshRPC(t *testing.T) {
	t.Parallel()
	sock, fake := serveCalendar(t)
	st := newMemSessionDays()
	job, err := calendarFactory(t, sock, st).calendarRefresh()
	if err != nil {
		t.Fatal(err)
	}
	res := job.Run(context.Background(), "2026-11-06", nil)
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	if fake.calls != 1 || !strings.HasPrefix(fake.asked[0], "XNYS 2026-10-29 ") {
		t.Fatalf("calls %d asked %v", fake.calls, fake.asked)
	}
	if res.Returned == 0 || len(st.rows) != res.Returned {
		t.Fatalf("returned %d, stored %d", res.Returned, len(st.rows))
	}
	fri := st.rows["XNYS2026-11-06"]
	if !fri.IsSession || fri.OpenAt.UTC().Format(time.RFC3339) != "2026-11-06T14:30:00Z" {
		t.Fatalf("friday %+v", fri)
	}
	if sat := st.rows["XNYS2026-11-07"]; sat.IsSession {
		t.Fatalf("saturday %+v", sat)
	}
}

func TestCalendarRefreshPysideUnreachable(t *testing.T) {
	t.Parallel()
	st := newMemSessionDays()
	keep := contracts.SessionDay{CalendarID: "XNYS", SessionDay: types.SerializableDate{Time: mustDay("2026-11-06")}, IsSession: true}
	st.rows["XNYS2026-11-06"] = keep
	f := calendarFactory(t, filepath.Join(shortTempDir(t), "absent.sock"), st)
	job, err := f.calendarRefresh()
	if err != nil {
		t.Fatalf("building the job with pyside down failed: %v", err)
	}
	res := job.Run(context.Background(), "2026-11-06", nil)
	var te contracts.TypedError
	if !errors.As(res.Err, &te) || te.Kind() != contracts.Retryable {
		t.Fatalf("err %v, want a retryable error", res.Err)
	}
	if len(st.rows) != 1 || st.rows["XNYS2026-11-06"] != keep {
		t.Fatalf("the stored calendar changed: %v", st.rows)
	}
	// The next run, with pyside up, works with the same job.
	sock, _ := serveCalendar(t)
	job2, _ := calendarFactory(t, sock, st).calendarRefresh()
	if res := job2.Run(context.Background(), "2026-11-06", nil); res.Err != nil {
		t.Fatal(res.Err)
	}
}

// TestSchedulerStartsWithoutPyside: a release with only bin/ot has no pyside directory; the scheduler wiring still
// builds calendar_refresh (which then writes the calendar through the socket) and only recon_bars is left out.
func TestSchedulerStartsWithoutPyside(t *testing.T) {
	t.Parallel()
	r := newRig(t, fullEnv+"OT_CALENDAR_SOCKET=/run/pyside.sock\nOT_PG_DSN_RECON=recon-dsn\nOT_REFBARS_PROJECT="+t.TempDir()+"\n")
	if err := runWired(r.a, nil); err != nil {
		t.Fatalf("wiring without a pyside directory failed: %v", err)
	}
	if r.calSocket != "/run/pyside.sock" {
		t.Fatalf("calendar socket %q", r.calSocket)
	}
	if r.calStore == nil {
		t.Fatal("calendar_refresh was not built")
	}
	if log := r.log.String(); !strings.Contains(log, "job left out") || !strings.Contains(log, "recon_bars") {
		t.Fatalf("recon_bars is not reported as left out: %q", log)
	}
	sock, _ := serveCalendar(t)
	st := newMemSessionDays()
	job, err := calendarFactory(t, sock, st).calendarRefresh()
	if err != nil {
		t.Fatal(err)
	}
	if res := job.Run(context.Background(), "2026-11-06", nil); res.Err != nil || len(st.rows) == 0 {
		t.Fatalf("run %v, rows %d", res.Err, len(st.rows))
	}
}

func TestCalendarSocketDefaultsToBrokerSocket(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		cfg  runOnceConfig
		want string
	}{
		"default": {runOnceConfig{socketPath: "/h/run/ibkr.sock"}, "/h/run/ibkr.sock"},
		"line":    {runOnceConfig{socketPath: "/h/run/ibkr.sock", calendarSocket: "/h/run/ibkr-a.sock"}, "/h/run/ibkr-a.sock"},
	} {
		if got := tc.cfg.calendarSocketPath(); got != tc.want {
			t.Fatalf("%s: %q", name, got)
		}
	}
}

func TestReconBarsHeldWithoutPysideProject(t *testing.T) {
	t.Parallel()
	f := calendarFactory(t, "", newMemSessionDays())
	if _, err := f.barSource("yfinance"); !errors.Is(err, errNoRefbarsProject) {
		t.Fatalf("err %v", err)
	}
	func(clock.SessionSource) {}(newCalendarSource(""))
}

// init is the one write of hasRefbarsProject, before any test runs.
func init() { hasRefbarsProject = testHasProject }

// testHasProject stands for the pyside directory of the checkout, which the working directory of a test
// (cmd/ot) does not hold; any other directory is looked at for real.
func testHasProject(dir string) bool {
	if filepath.Base(dir) == "pyside" {
		return true
	}
	_, err := os.Stat(filepath.Join(dir, "pyproject.toml"))
	return err == nil
}
