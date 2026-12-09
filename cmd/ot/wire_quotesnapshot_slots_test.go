package main

import (
	"context"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/sched"
	"github.com/andrewrong/optdesk/internal/store"
)

type qsBroker struct{ broker.Broker }

func (qsBroker) Snapshot(_ context.Context, _ broker.Kind, cs []broker.Contract) ([]broker.Quote, error) {
	px := 1.0
	out := make([]broker.Quote, len(cs))
	for i, c := range cs {
		out[i] = broker.Quote{Contract: c, Status: broker.StatusOK, Bid: &px, Ask: &px, Last: &px}
	}
	return out, nil
}

type qsResolver struct{}

func (qsResolver) ResolveInstrument(context.Context, store.Identifier, store.InstrumentSpec, []store.Identifier) (int64, error) {
	return 1, nil
}

type qsWriter struct{ slots []string }

func (w *qsWriter) InsertQuoteSnapshots(_ context.Context, rows []contracts.QuoteSnapshot) error {
	for _, r := range rows {
		w.slots = append(w.slots, r.Slot)
	}
	return nil
}

// qsCalendar makes every day an ordinary session closing at 16:00 New York time.
type qsCalendar struct{ loc *time.Location }

func (c qsCalendar) Session(_ context.Context, id string, day contracts.Day) (clock.Session, error) {
	d, err := time.ParseInLocation(time.DateOnly, string(day), c.loc)
	if err != nil {
		return clock.Session{}, err
	}
	return clock.Session{CalendarID: id, Day: day, IsSession: true,
		OpenAt: d.Add(9*time.Hour + 30*time.Minute), CloseAt: d.Add(16 * time.Hour)}, nil
}

func (c qsCalendar) NextSession(ctx context.Context, id string, day contracts.Day) (clock.Session, error) {
	d, err := time.Parse(time.DateOnly, string(day))
	if err != nil {
		return clock.Session{}, err
	}
	return c.Session(ctx, id, contracts.Day(d.AddDate(0, 0, 1).Format(time.DateOnly)))
}

// covers: A4
func TestWiredQuoteSnapshotStartsEachSlot(t *testing.T) {
	t.Parallel()
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	clk := clockwork.NewFakeClockAt(time.Date(2026, 11, 4, 0, 0, 0, 0, loc))
	// The job as the production wiring builds it: the constructor of newDeps and the embedded job.toml.
	j, err := newDeps().newQuoteSnapshot(qsBroker{}, qsResolver{}, &qsWriter{}, clk)
	if err != nil {
		t.Fatal(err)
	}
	cal, anchor, zone, offset := j.(runner.Scheduled).Schedule()
	slot := runner.Slot{JobID: j.ID(), CalendarID: cal, Anchor: anchor, Zone: zone, Offset: offset}
	if r, ok := j.(runner.Repeated); ok {
		slot.Every, slot.Span = r.Repeat()
	}
	from := time.Date(2026, 11, 4, 0, 0, 0, 0, loc)
	starts, err := sched.NextStarts(context.Background(), qsCalendar{loc}, []runner.Slot{slot}, from, 1)
	if err != nil {
		t.Fatal(err)
	}
	day := contracts.Day("2026-11-04")
	keys, _, err := j.Plan(context.Background(), day)
	if err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"0945", "1230", "1530"} {
		at, err := time.ParseInLocation("2006-01-02 1504", "2026-11-04 "+label, loc)
		if err != nil {
			t.Fatal(err)
		}
		collected := false
		for _, s := range starts {
			// The grace of the slot is 10 minutes (grace_minutes of job.toml).
			if s.At.Before(at) || s.At.After(at.Add(10*time.Minute)) {
				continue
			}
			w := &qsWriter{}
			jj, err := newDeps().newQuoteSnapshot(qsBroker{}, qsResolver{}, w, clockwork.NewFakeClockAt(s.At))
			if err != nil {
				t.Fatal(err)
			}
			jj.Run(context.Background(), day, keys)
			collected = collected || (len(w.slots) > 0 && w.slots[0] == label)
		}
		if !collected {
			t.Errorf("no start inside the window of slot %s collects it", label)
		}
	}
}
