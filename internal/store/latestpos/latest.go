// Package latestpos finds the newest day, at or before a cutoff day, on which an account holds positions.
package latestpos

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// Reader reads the positions of an account on a day; a store.AccountReader is one.
type Reader interface {
	Positions(ctx context.Context, alias, day string) ([]store.Position, error)
}

// Limit is how far back Find looks, in calendar days (Days) or in sessions (Sessions).
type Limit struct {
	back      int
	bySession bool
	sessions  []contracts.Day
}

// Days looks at the cutoff day and the n calendar days before it.
func Days(n int) Limit { return Limit{back: n} }

// Sessions looks at session days only: the cutoff day if it is one of sessionDays, and the n session days before
// it. sessionDays may be in any order.
func Sessions(n int, sessionDays []contracts.Day) Limit {
	return Limit{back: n, bySession: true, sessions: sessionDays}
}

// Find returns the newest day within limit of cutoff on which alias has positions, with the rows of that day.
// Without such a day found is false and err is nil. A read error is returned and ends the search.
func Find(ctx context.Context, r Reader, alias string, cutoff time.Time, limit Limit) (day contracts.Day, rows []store.Position, found bool, err error) {
	for _, d := range limit.daysBefore(cutoff) {
		rows, err := r.Positions(ctx, alias, string(d))
		if err != nil {
			return "", nil, false, fmt.Errorf("read positions of %s: %w", d, err)
		}
		if len(rows) > 0 {
			return d, rows, true, nil
		}
	}
	return "", nil, false, nil
}

// daysBefore is the days Find reads for cutoff, newest first.
func (l Limit) daysBefore(cutoff time.Time) []contracts.Day {
	dayAt := func(back int) contracts.Day {
		return contracts.Day(cutoff.AddDate(0, 0, -back).Format(time.DateOnly))
	}
	var out []contracts.Day
	if !l.bySession {
		for back := 0; back <= l.back; back++ {
			out = append(out, dayAt(back))
		}
		return out
	}
	last := dayAt(0)
	newestFirst := slices.Clone(l.sessions)
	slices.Sort(newestFirst)
	slices.Reverse(newestFirst)
	before := 0
	for _, d := range newestFirst {
		if d > last || before == l.back && d < last {
			continue
		}
		if d < last {
			before++
		}
		out = append(out, d)
	}
	return out
}
