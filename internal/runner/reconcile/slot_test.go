package reconcile

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store"
)

type slotCheckable interface {
	CheckSlot(ctx context.Context, day contracts.Day, jobIDs []string, spawn runner.Spawn) error
}

func checkSlot(t *testing.T, rec *reconciler, sp *spawnLog, ids ...string) {
	t.Helper()
	c, ok := any(rec).(slotCheckable)
	if !ok {
		t.Fatal("the reconciler has no slot check")
	}
	if err := c.CheckSlot(context.Background(), detDay, ids, sp.spawn); err != nil {
		t.Fatal(err)
	}
}

// slotLedger records the days whose ledger rows are read, and the calls that move the cursor or the expected keys.
type slotLedger struct {
	*fakeLedger
	read                    []contracts.Day
	cursorReads, cursorSets int
	expectedPuts            int
}

func (l *slotLedger) Expected(ctx context.Context, d contracts.Day) ([]contracts.ExpectedKey, string, error) {
	l.read = append(l.read, d)
	return l.fakeLedger.Expected(ctx, d)
}

func (l *slotLedger) Present(ctx context.Context, d contracts.Day) (map[contracts.ExpectedKey]store.PresentStatus, error) {
	l.read = append(l.read, d)
	return l.fakeLedger.Present(ctx, d)
}

func (l *slotLedger) Runs(ctx context.Context, d contracts.Day) ([]store.Run, error) {
	l.read = append(l.read, d)
	return l.fakeLedger.Runs(ctx, d)
}

func (l *slotLedger) Cursor(ctx context.Context) (store.Cursor, error) {
	l.cursorReads++
	return l.fakeLedger.Cursor(ctx)
}

func (l *slotLedger) SetCursor(ctx context.Context, c store.Cursor) error {
	l.cursorSets++
	return l.fakeLedger.SetCursor(ctx, c)
}

func (l *slotLedger) PutExpected(ctx context.Context, d contracts.Day, h string, k []contracts.ExpectedKey) error {
	l.expectedPuts++
	return l.fakeLedger.PutExpected(ctx, d, h, k)
}

// slotRec is a reconciler behind a cursor two sessions back, so that a full walk would read the day before detDay.
func slotRec(led *slotLedger, jobs ...contracts.Job) *reconciler {
	led.cursor = store.Cursor{Day: "2026-11-02"}
	cal := fakeCalendar{sessions: []clock.Session{
		{CalendarID: "XNYS", Day: "2026-11-03", IsSession: true, OpenAt: utc("2026-11-03T14:30:00Z"), CloseAt: utc("2026-11-03T21:00:00Z")},
		{CalendarID: "XNYS", Day: detDay, IsSession: true, OpenAt: utc("2026-11-04T14:30:00Z"), CloseAt: utc("2026-11-04T21:00:00Z")},
	}}
	clk := clockwork.NewFakeClockAt(utc("2026-11-04T16:00:00Z"))
	return newReconciler(led, nil, cal, clk, jobs, runner.WindowRule{CalendarID: "XNYS"}, nil)
}

func TestSlotCheckPlansOnlyRepeatedJobs(t *testing.T) {
	t.Parallel()
	// covers: A1
	led := &slotLedger{fakeLedger: newLedger()}
	spot := &planCount{fakeJob: &fakeJob{id: "spot", keys: []contracts.ExpectedKey{keyA}}}
	other := &planCount{fakeJob: &fakeJob{id: "other", keys: []contracts.ExpectedKey{keyB}}}
	rec := slotRec(led, spot, other)

	sp := newSpawnLog(false) // a Spawn starts its run in a goroutine
	checkSlot(t, rec, sp, "spot")
	sp.wg.Wait()

	if spot.n != 1 || other.n != 0 {
		t.Fatalf("Plan calls: spot %d, other %d; want 1 and 0", spot.n, other.n)
	}
	if i := slices.IndexFunc(led.read, func(d contracts.Day) bool { return d != detDay }); i >= 0 {
		t.Fatalf("the ledger of %s was read", led.read[i])
	}
}

func TestSlotCheckRunsDueKeysAndDependents(t *testing.T) {
	t.Parallel()
	// covers: A5
	led := &slotLedger{fakeLedger: newLedger()}
	spot := &fakeJob{id: "up", keys: []contracts.ExpectedKey{keyA, keyB, keyC}}
	after := dep(-6*time.Hour, contracts.ExpectedKey{DatasetID: "dsd", SubjectKey: "d"})
	other := &fakeJob{id: "other", keys: []contracts.ExpectedKey{{DatasetID: "dso", SubjectKey: "o"}}}
	rec := slotRec(led, spot, after, other)
	if err := led.MarkPresent(context.Background(), detDay, keyA, store.StatusPresent); err != nil {
		t.Fatal(err)
	}

	sp := newSpawnLog(false)
	checkSlot(t, rec, sp, "up")
	sp.wg.Wait() // the dependents end within the spawned run: its context is cancelled when it returns

	if !slices.Equal(spot.calls, []contracts.ExpectedKey{keyB, keyC}) {
		t.Fatalf("the job ran %v, want the two missing keys", spot.calls)
	}
	if !slices.Equal(after.calls, after.keys) {
		t.Fatalf("the dependent ran %v, want %v", after.calls, after.keys)
	}
	if len(other.calls) != 0 {
		t.Fatalf("an unrelated job ran %v", other.calls)
	}
}

func TestSlotCheckKeepsCursorAndExpected(t *testing.T) {
	t.Parallel()
	// covers: A6
	led := &slotLedger{fakeLedger: newLedger()}
	spot := &fakeJob{id: "spot", keys: []contracts.ExpectedKey{keyA}}
	rec := slotRec(led, spot, &fakeJob{id: "other", keys: []contracts.ExpectedKey{keyB}})
	led.expected[detDay], led.hash[detDay] = []contracts.ExpectedKey{keyA, keyB}, "full"

	sp := newSpawnLog(false) // a Spawn starts its run in a goroutine
	checkSlot(t, rec, sp, "spot")
	sp.wg.Wait()

	if led.cursorSets != 0 || led.cursor.Day != "2026-11-02" {
		t.Fatalf("cursor = %q after %d writes, want it untouched", led.cursor.Day, led.cursorSets)
	}
	if led.expectedPuts != 0 || led.hash[detDay] != "full" {
		t.Fatalf("expected keys written %d times, hash %q", led.expectedPuts, led.hash[detDay])
	}
}
