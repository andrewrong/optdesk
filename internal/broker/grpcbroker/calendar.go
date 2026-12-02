package grpcbroker

import (
	"context"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	pb "github.com/andrewrong/optdesk/internal/contracts/genpb"
	"github.com/atombender/go-jsonschema/pkg/types"
)

// calendarTimeout bounds one SessionDays call, dial included: pyside builds 400 days of one calendar in a few seconds.
const calendarTimeout = 60 * time.Second

var _ clock.SessionSource = (*CalendarSource)(nil)

// CalendarSource is a clock.SessionSource over the CalendarService of pyside on a Unix socket. It is lazy: New
// opens nothing, and every call dials, asks once and closes, so a pyside that is down or restarted costs one
// failed run and nothing else.
type CalendarSource struct {
	socket  string
	timeout time.Duration
}

// NewCalendarSource returns the source over the socket at socketPath; the path is read and dialed only by a call.
func NewCalendarSource(socketPath string) *CalendarSource {
	return &CalendarSource{socket: socketPath, timeout: calendarTimeout}
}

// SessionDays asks pyside for the rows of calendarID over from..to, one call and no retry. An unreachable socket
// or a deadline is Retryable; an answer that does not cover the days is Permanent.
func (c *CalendarSource) SessionDays(ctx context.Context, calendarID string, from, to contracts.Day) ([]contracts.SessionDay, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	conn, err := connect(ctx, c.socket)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()
	resp, err := pb.NewCalendarServiceClient(conn).SessionDays(ctx, &pb.SessionDaysRequest{
		CalendarId: calendarID, FromDay: string(from), ToDay: string(to),
	})
	if err != nil {
		return nil, wrapErr(ctx, "session days", err)
	}
	return fromSessionDays(resp, calendarID, from, to)
}

// fromSessionDays converts the answer and checks it: one row per calendar day of from..to, ascending, of the
// calendar asked for, a session day opening before it closes.
func fromSessionDays(resp *pb.SessionDaysResponse, calendarID string, from, to contracts.Day) ([]contracts.SessionDay, error) {
	first, err1 := time.Parse(time.DateOnly, string(from))
	last, err2 := time.Parse(time.DateOnly, string(to))
	if err1 != nil || err2 != nil {
		return nil, permanent("session days: the requested days are not dates")
	}
	days := resp.GetDays()
	if want := int(last.Sub(first).Hours()/24) + 1; len(days) != want {
		return nil, permanent("session days: the rows do not cover the requested days")
	}
	out := make([]contracts.SessionDay, len(days))
	for i, d := range days {
		row, err := fromSessionDay(d, calendarID, first.AddDate(0, 0, i))
		if err != nil {
			return nil, err
		}
		out[i] = row
	}
	return out, nil
}

func fromSessionDay(d *pb.SessionDay, calendarID string, day time.Time) (contracts.SessionDay, error) {
	if d.GetCalendarId() != calendarID {
		return contracts.SessionDay{}, permanent("session days: a row has another calendar id than requested")
	}
	if d.GetDay() != day.Format(time.DateOnly) {
		return contracts.SessionDay{}, permanent("session days: the days are not one row per calendar day, ascending")
	}
	open, err1 := time.Parse(time.RFC3339, d.GetOpenAt())
	closeAt, err2 := time.Parse(time.RFC3339, d.GetCloseAt())
	if err1 != nil || err2 != nil {
		return contracts.SessionDay{}, permanent("session days: an instant is not RFC 3339")
	}
	if d.GetIsSession() && !open.Before(closeAt) {
		return contracts.SessionDay{}, permanent("session days: a session day needs open_at before close_at")
	}
	return contracts.SessionDay{
		CalendarID: calendarID, SessionDay: types.SerializableDate{Time: day},
		IsSession: d.GetIsSession(), EarlyClose: d.GetEarlyClose(), OpenAt: open.UTC(), CloseAt: closeAt.UTC(),
	}, nil
}
