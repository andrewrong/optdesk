package main

import (
	"context"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/fxrefresh"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/sched"
	"github.com/andrewrong/optdesk/internal/store/bar"
)

type fxSlotsUpserter struct{}

func (fxSlotsUpserter) UpsertFxRatesIntraday(context.Context, []contracts.FxRate, string) (bar.FxWriteCount, error) {
	return bar.FxWriteCount{}, nil
}

type fxSlotsClock struct{ t time.Time }

func (c fxSlotsClock) Now() time.Time { return c.t }

// fxSlotsCal: every day is a session of XNYS.
type fxSlotsCal struct{}

func (fxSlotsCal) Session(_ context.Context, id string, day contracts.Day) (clock.Session, error) {
	return clock.Session{CalendarID: id, Day: day, IsSession: true}, nil
}

func (fxSlotsCal) NextSession(context.Context, string, contracts.Day) (clock.Session, error) {
	return clock.Session{}, nil
}

// TestFxIntradayStartsAtEverySlot: the scheduler reads the repeat of fx_intraday and starts it at every configured
// slot of a session day, and each slot is a key of its own that falls due at that start.
func TestFxIntradayStartsAtEverySlot(t *testing.T) {
	t.Parallel()
	j, err := fxrefresh.NewIntraday(struct{ broker.Broker }{}, fxSlotsUpserter{}, fxSlotsClock{})
	if err != nil {
		t.Fatal(err)
	}
	rep, ok := j.(runner.Repeated)
	if !ok {
		t.Fatal("fx_intraday is not runner.Repeated")
	}
	kd, ok := j.(runner.KeyDue)
	if !ok {
		t.Fatal("fx_intraday is not runner.KeyDue")
	}
	cal, anchor, zone, offset := j.(runner.Scheduled).Schedule()
	every, span := rep.Repeat()
	slot := runner.Slot{JobID: j.ID(), CalendarID: cal, Anchor: anchor, Zone: zone, Offset: offset, Every: every, Span: span}
	starts, err := sched.NextStarts(context.Background(), fxSlotsCal{}, []runner.Slot{slot}, time.Date(2026, 11, 9, 0, 0, 0, 0, time.UTC), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(starts) != 13 || every != 30*time.Minute {
		t.Fatalf("%d starts every %v, want 13 every 30m (09:30 to 15:30 ET)", len(starts), every)
	}
	keys, _, err := j.Plan(context.Background(), "2026-11-09")
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != len(starts) {
		t.Fatalf("%d keys for %d starts", len(keys), len(starts))
	}
	for i, k := range keys {
		at, ok := kd.KeyDueAt("2026-11-09", k.SubjectKey)
		if !ok || !at.Equal(starts[i].At) {
			t.Fatalf("key %s due %v, start %v", k.SubjectKey, at, starts[i].At)
		}
	}
}
