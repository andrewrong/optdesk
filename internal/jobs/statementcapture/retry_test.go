package statementcapture

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

type closingCalendar struct{ fakeCalendar }

func (c closingCalendar) Session(ctx context.Context, id string, d contracts.Day) (clock.Session, error) {
	s, err := c.fakeCalendar.Session(ctx, id, d)
	t, _ := time.Parse(time.DateOnly, string(d))
	s.CloseAt = t.Add(21 * time.Hour)
	return s, err
}

// storedRows is the account store: the capture rows each alias holds on a day.
type storedRows map[string]int // alias|day

func (s storedRows) Positions(_ context.Context, alias, day string) ([]store.Position, error) {
	return make([]store.Position, s[alias+"|"+day]), nil
}

func (s storedRows) Values(context.Context, string, string) ([]store.AccountValue, error) {
	return nil, nil
}

func retryJob(t *testing.T, existing DayReader, gateway ...string) *job {
	t.Helper()
	r := newRig()
	j, err := newJob(Config{Aliases: []string{"wife", "daughter", "gw"}, Gateway: gateway, Existing: existing, Sections: r.sec,
		Account: r.acc, Marks: r.mk, Calendar: closingCalendar{r.cal}, Clock: clockwork.NewFakeClock()}, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func TestStatementCaptureOptsIntoEmptyRetry(t *testing.T) {
	t.Parallel()
	j := retryJob(t, storedRows{}, "gw")
	er, ok := any(j).(interface{ EmptyRetryCap() int })
	if !ok || er.EmptyRetryCap() < 2 {
		t.Fatalf("EmptyRetryCap missing or below 2: ok %v", ok)
	}
	kd, ok := any(j).(interface {
		KeyDueAt(day, subject string) (time.Time, bool)
	})
	if !ok {
		t.Fatal("no KeyDueAt")
	}
	at, known := kd.KeyDueAt("2026-12-02", "flex")
	if want := time.Date(2026, 12, 3, 11, 0, 0, 0, time.UTC); !known || !at.Equal(want) {
		t.Fatalf("due %v (known %v), want %v: the close plus the 840m offset", at, known, want)
	}
}

func TestStatementCaptureCountsRowsOfEveryStatementAlias(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		rows storedRows
		want int
	}{
		{"one statement alias without rows", storedRows{"wife|2026-12-02": 3}, 0},
		{"every statement alias has rows", storedRows{"wife|2026-12-02": 3, "daughter|2026-12-02": 2}, 2},
		{"the gateway alias is not counted", storedRows{"gw|2026-12-02": 9}, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			j := retryJob(t, tc.rows, "gw")
			rc, ok := any(j).(interface {
				UsableRows(ctx context.Context, day, subject string) (int, error)
			})
			if !ok {
				t.Fatal("no UsableRows")
			}
			got, err := rc.UsableRows(context.Background(), "2026-12-02", "flex")
			if err != nil || got != tc.want {
				t.Fatalf("UsableRows = %d, %v; want %d", got, err, tc.want)
			}
		})
	}
}
