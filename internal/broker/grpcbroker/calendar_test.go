package grpcbroker

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/andrewrong/optdesk/internal/contracts"
	pb "github.com/andrewrong/optdesk/internal/contracts/genpb"
)

type fakeCalendar struct {
	pb.UnimplementedCalendarServiceServer
	resp *pb.SessionDaysResponse
	err  error
}

func (f fakeCalendar) SessionDays(context.Context, *pb.SessionDaysRequest) (*pb.SessionDaysResponse, error) {
	return f.resp, f.err
}

func serveCalendar(t *testing.T, f fakeCalendar) *CalendarSource {
	t.Helper()
	path := filepath.Join(t.TempDir(), "s")
	l, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", path)
	if err != nil {
		t.Fatal(err)
	}
	srv := grpc.NewServer()
	pb.RegisterCalendarServiceServer(srv, f)
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(srv.Stop)
	return NewCalendarSource(path)
}

func row(cal, day string, session bool, open, closeAt string) *pb.SessionDay {
	return &pb.SessionDay{CalendarId: cal, Day: day, IsSession: session, OpenAt: open, CloseAt: closeAt}
}

func kindOfErr(t *testing.T, err error) contracts.ErrorKind {
	t.Helper()
	te, ok := errors.AsType[contracts.TypedError](err)
	if !ok {
		t.Fatalf("not a typed error: %v", err)
	}
	return te.Kind()
}

func TestCalendarSourceSessionDays(t *testing.T) {
	t.Parallel()
	ok := &pb.SessionDaysResponse{Days: []*pb.SessionDay{
		row("XNYS", "2026-11-06", true, "2026-11-06T14:30:00Z", "2026-11-06T21:00:00Z"),
		row("XNYS", "2026-11-07", false, "2026-11-07T00:00:00Z", "2026-11-07T00:00:00Z"),
	}}
	tests := []struct {
		name string
		f    fakeCalendar
		want contracts.ErrorKind // empty: success
	}{
		{"ok", fakeCalendar{resp: ok}, ""},
		{"too few rows", fakeCalendar{resp: &pb.SessionDaysResponse{Days: ok.Days[:1]}}, contracts.Permanent},
		{"other calendar", fakeCalendar{resp: &pb.SessionDaysResponse{Days: []*pb.SessionDay{
			row("XTKS", "2026-11-06", false, "2026-11-06T00:00:00Z", "2026-11-06T00:00:00Z"), ok.Days[1]}}}, contracts.Permanent},
		{"open after close", fakeCalendar{resp: &pb.SessionDaysResponse{Days: []*pb.SessionDay{
			row("XNYS", "2026-11-06", true, "2026-11-06T21:00:00Z", "2026-11-06T14:30:00Z"), ok.Days[1]}}}, contracts.Permanent},
		{"bad instant", fakeCalendar{resp: &pb.SessionDaysResponse{Days: []*pb.SessionDay{
			row("XNYS", "2026-11-06", true, "x", "y"), ok.Days[1]}}}, contracts.Permanent},
		{"wrong day", fakeCalendar{resp: &pb.SessionDaysResponse{Days: []*pb.SessionDay{ok.Days[1], ok.Days[0]}}}, contracts.Permanent},
		{"unavailable", fakeCalendar{err: status.Error(codes.Unavailable, "down")}, contracts.Retryable},
		{"internal", fakeCalendar{err: status.Error(codes.Internal, "boom")}, contracts.Retryable},
		{"invalid argument", fakeCalendar{err: status.Error(codes.InvalidArgument, "bad")}, contracts.Permanent},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rows, err := serveCalendar(t, tc.f).SessionDays(context.Background(), "XNYS", "2026-11-06", "2026-11-07")
			if tc.want == "" {
				if err != nil || len(rows) != 2 || !rows[0].IsSession || rows[1].IsSession {
					t.Fatalf("rows %v err %v", rows, err)
				}
				return
			}
			if err == nil || kindOfErr(t, err) != tc.want {
				t.Fatalf("err %v, want kind %s", err, tc.want)
			}
		})
	}
}

func TestCalendarSourceUnreachableIsRetryable(t *testing.T) {
	t.Parallel()
	src := NewCalendarSource(filepath.Join(t.TempDir(), "absent"))
	_, err := src.SessionDays(context.Background(), "XNYS", "2026-11-06", "2026-11-07")
	if err == nil || kindOfErr(t, err) != contracts.Retryable {
		t.Fatalf("err %v", err)
	}
}
