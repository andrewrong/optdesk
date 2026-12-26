package reconcile

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// repairLookbackDays is how many calendar days before the cursor the repair at start looks at.
const repairLookbackDays = 30

// rowCounter is the optional method of a job that can count, in the real table, the usable rows of a key on a
// day. A mark whose count is 0 is taken back at start (repairStaleMarks).
type rowCounter interface {
	UsableRows(ctx context.Context, day, subjectKey string) (int, error)
}

// presentUnmarker is the optional method of the ledger that takes a mark back.
type presentUnmarker interface {
	UnmarkPresent(ctx context.Context, day contracts.Day, key contracts.ExpectedKey) error
}

// repairStaleMarks takes back, for the days from the lookback start up to upTo (also the days after the cursor),
// every done or no_value mark whose key has no usable row in the real table (the job's rowCounter), so the next
// turn collects it again. A key recorded as empty at the retry cap keeps its mark. The cursor goes back to the day
// before the earliest day repaired when that is before it, and is never moved forward. The answer is read from the
// tables, not from a list of days.
func (r *reconciler) repairStaleMarks(ctx context.Context, cur store.Cursor, upTo contracts.Day) error {
	un, ok := r.ledger.(presentUnmarker)
	if !ok || cur.Day == "" {
		return nil
	}
	curDay, err := time.Parse(time.DateOnly, string(cur.Day))
	if err != nil {
		return fmt.Errorf("repair marks: cursor day: %w", err)
	}
	from := contracts.Day(curDay.AddDate(0, 0, -repairLookbackDays).Format(time.DateOnly))
	days, sessions, err := r.walk(ctx, from, upTo)
	if err != nil {
		return err
	}
	var earliest contracts.Day
	for _, d := range days {
		n, err := r.repairDay(ctx, un, d, sessions[d])
		if err != nil {
			return err
		}
		if n > 0 && (earliest == "" || d < earliest) {
			earliest = d
		}
	}
	if earliest == "" {
		return nil
	}
	before := time.Time{}
	if t, err := time.Parse(time.DateOnly, string(earliest)); err == nil {
		before = t.AddDate(0, 0, -1)
	}
	back := contracts.Day(before.Format(time.DateOnly))
	if back >= cur.Day {
		return nil // repair never moves the cursor forward
	}
	return r.ledger.SetCursor(ctx, store.Cursor{Day: back})
}

// repairDay unmarks the stale keys of one day and returns how many it took back.
func (r *reconciler) repairDay(ctx context.Context, un presentUnmarker, day contracts.Day, sess daySessions) (int, error) {
	if r.onlyLedgerJobs() {
		return 0, nil
	}
	present, err := r.ledger.Present(ctx, day)
	if err != nil || len(present) == 0 {
		return 0, err
	}
	runs, err := r.ledger.Runs(ctx, day)
	if err != nil {
		return 0, err
	}
	p, err := r.plan(ctx, day, sess)
	if err != nil {
		return 0, err
	}
	n := 0
	for k, st := range present {
		if _, ledger := ledgeredOf(p.job[k]); ledger {
			continue
		}
		rc, ok := p.job[k].(rowCounter)
		if !ok || (st == store.StatusNoValue && cappedEmpty(runs, k)) {
			continue
		}
		rows, err := rc.UsableRows(ctx, string(day), k.SubjectKey)
		if err != nil || rows > 0 {
			continue // an unreadable table repairs nothing
		}
		if err := un.UnmarkPresent(ctx, day, k); err != nil {
			return n, fmt.Errorf("unmark %s %s: %w", day, k.DatasetID, err)
		}
		r.log.InfoContext(ctx, "mark taken back", "job", p.job[k].ID(), "dataset", k.DatasetID, "key", k.SubjectKey, "day", string(day), "reason", reasonEmpty)
		n++
	}
	return n, nil
}

// cappedEmpty reports whether a run of key was the one that recorded it as empty at the retry cap.
func cappedEmpty(runs []store.Run, key contracts.ExpectedKey) bool {
	return slices.ContainsFunc(runs, func(run store.Run) bool { return run.Key == key && run.ReasonCode == reasonEmpty })
}

// repairOnce runs repairStaleMarks on the first Reconcile of this reconciler, the start of the scheduler.
func (r *reconciler) repairOnce(ctx context.Context, cur store.Cursor, upTo contracts.Day) (err error) {
	r.repaired.Do(func() { err = r.repairStaleMarks(ctx, cur, upTo) })
	return err
}
