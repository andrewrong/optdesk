package main

import (
	"context"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
)

type fakeClockCal struct{ open time.Time }

func (f fakeClockCal) Session(_ context.Context, id string, day contracts.Day) (clock.Session, error) {
	return clock.Session{CalendarID: id, Day: day, IsSession: true, OpenAt: f.open}, nil
}

func (fakeClockCal) NextSession(context.Context, string, contracts.Day) (clock.Session, error) {
	return clock.Session{}, nil
}

// covers: A1
func TestCandidatesConfigCalendarWired(t *testing.T) {
	t.Parallel()
	open := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	cfg := candidatesConfig(time.UTC, "r", "b", "candidates", candidateReaders{Calendar: newCandidateCalendar(fakeClockCal{open: open})})
	if cfg.Calendar == nil {
		t.Fatal("Config.Calendar is nil")
	}
	s, err := cfg.Calendar.Session(context.Background(), "XTKS", "2026-12-18")
	if err != nil || !s.IsSession || !s.OpenAt.Equal(open) {
		t.Fatalf("Session = %+v, %v", s, err)
	}
	if bare := candidatesConfig(time.UTC, "r", "b", "candidates", candidateReaders{}); bare.Calendar != nil {
		t.Fatal("no calendar must stay nil")
	}
}
