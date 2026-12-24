package calendar

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/contracts"
)

func wantKind(t *testing.T, err error, kind contracts.ErrorKind) {
	t.Helper()
	var te contracts.TypedError
	if !errors.As(err, &te) || te.Kind() != kind {
		t.Fatalf("error = %v, want %s", err, kind)
	}
}

// covers: A1
func TestCalendarCachesSessionDays(t *testing.T) {
	t.Parallel()
	src := typedRows()
	cal := NewCalendar(src)
	ctx := context.Background()
	for range 3 {
		s, err := cal.Session(ctx, "XNYS", "2026-11-27")
		if err != nil || !s.IsSession || !s.EarlyClose || !s.CloseAt.Equal(mustTime("2026-11-27T18:00:00Z")) {
			t.Fatalf("Session 11-27: %+v %v", s, err)
		}
		s, err = cal.Session(ctx, "XNYS", "2026-11-26")
		if err != nil || s.IsSession {
			t.Fatalf("Session 11-26: %+v %v", s, err)
		}
		s, err = cal.NextSession(ctx, "XNYS", "2026-10-30")
		if err != nil || s.Day != "2026-11-02" || !s.OpenAt.Equal(mustTime("2026-11-02T14:30:00Z")) {
			t.Fatalf("NextSession 10-30: %+v %v", s, err)
		}
		_, err = cal.Session(ctx, "XNYS", "2026-12-15") // inside the loaded range, no row
		wantKind(t, err, contracts.UnknownCalendar)
	}
	if src.calls != 1 {
		t.Fatalf("source reads = %d, want 1", src.calls)
	}
}

// flakySource fails its first read and answers like fakeSource after it.
type flakySource struct{ *fakeSource }

func (f flakySource) SessionDays(ctx context.Context, id string, from, to contracts.Day) ([]contracts.SessionDay, error) {
	rows, err := f.fakeSource.SessionDays(ctx, id, from, to)
	if f.calls == 1 {
		return nil, errors.New("connection reset")
	}
	return rows, err
}

// covers: A3
func TestCalendarReadErrorNotCached(t *testing.T) {
	t.Parallel()
	src := flakySource{typedRows()}
	cal := NewCalendar(src)
	ctx := context.Background()
	_, err := cal.Session(ctx, "XNYS", "2026-11-04")
	wantKind(t, err, contracts.Retryable)
	for range 2 {
		s, err := cal.Session(ctx, "XNYS", "2026-11-04")
		if err != nil || !s.IsSession {
			t.Fatalf("after the failure: %+v %v", s, err)
		}
	}
	if src.calls != 2 {
		t.Fatalf("source reads = %d, want 2: the failed one and one more", src.calls)
	}
}

// covers: A2
func TestCalendarCacheExpiresAfterTenMinutes(t *testing.T) {
	t.Parallel()
	src := typedRows()
	clk := clockwork.NewFakeClockAt(mustTime("2026-11-04T12:00:00Z"))
	cal := NewCalendarWithClock(src, clk)
	ctx := context.Background()
	closeAt := func() time.Time {
		t.Helper()
		s, err := cal.Session(ctx, "XNYS", "2026-11-04")
		if err != nil {
			t.Fatal(err)
		}
		return s.CloseAt
	}
	old, fresh := mustTime("2026-11-04T21:00:00Z"), mustTime("2026-11-04T18:00:00Z")
	closeAt()
	src.rows[5] = row("2026-11-04", true, "2026-11-04T14:30:00Z", "2026-11-04T18:00:00Z", true)
	clk.Advance(10 * time.Minute)
	if got := closeAt(); !got.Equal(old) || src.calls != 1 {
		t.Fatalf("at 10 minutes: close %v, reads %d; want the cached %v, 1", got, src.calls, old)
	}
	clk.Advance(time.Second)
	for range 2 {
		if got := closeAt(); !got.Equal(fresh) {
			t.Fatalf("after 10 minutes: close %v, want %v", got, fresh)
		}
	}
	if src.calls != 2 {
		t.Fatalf("source reads = %d, want 2", src.calls)
	}
}
