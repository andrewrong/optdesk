package fillprogress

import (
	"cmp"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// The records of the empty answers, one for each run of days (Progress.EmptyRuns).

// tailWait is how long after an empty answer a day with no later value is left alone: its value may not be published
// yet (a trial value).
const tailWait = 4 * time.Hour

// emptyRuns are the records of p. A row stored before them has only the count of its first gap.
func emptyRuns(p Progress) []EmptyRun {
	if len(p.EmptyRuns) > 0 || p.EmptyTries == 0 || p.GapFrom == "" {
		return p.EmptyRuns
	}
	return []EmptyRun{{From: p.GapFrom, Through: max(p.GapFrom, p.EmptyThrough), Tries: p.EmptyTries, Day: p.EmptyDay,
		At: p.LastTryAt}}
}

// runOf returns the record that holds d.
func runOf(runs []EmptyRun, d contracts.Day) (EmptyRun, bool) {
	i := slices.IndexFunc(runs, func(r EmptyRun) bool { return r.From <= d && d <= r.Through })
	if i < 0 {
		return EmptyRun{}, false
	}
	return runs[i], true
}

// waitsAfterEmpty reports whether the empty answer for d is too recent to ask again: with a later value (last is the
// newest day with one) until the next UTC day, else for tailWait.
func waitsAfterEmpty(runs []EmptyRun, d, last contracts.Day, now time.Time) bool {
	run, ok := runOf(runs, d)
	switch {
	case !ok:
		return false
	case last > d:
		return run.Day == utcDate(now)
	default:
		return now.Before(run.At.Add(tailWait))
	}
}

// mirror repeats the record of the first gap in EmptyTries, EmptyDay and EmptyThrough.
func mirror(p Progress) Progress {
	run, ok := runOf(p.EmptyRuns, p.GapFrom)
	if !ok {
		p.EmptyTries, p.EmptyDay, p.EmptyThrough = 0, "", ""
		return p
	}
	p.EmptyTries, p.EmptyDay, p.EmptyThrough = run.Tries, run.Day, run.Through
	return p
}

// after drops the records, or the part of them, up to done.
func after(runs []EmptyRun, done contracts.Day) []EmptyRun {
	var out []EmptyRun
	for _, r := range runs {
		if r.Through <= done {
			continue
		}
		if r.From <= done {
			r.From = shift(done, 1)
		}
		out = append(out, r)
	}
	return out
}

// countEmpty adds an empty answer at at for the days of asked that have no value: each of them counts the UTC day of
// at once.
func countEmpty(runs []EmptyRun, asked []Range, valued []contracts.Day, at time.Time) []EmptyRun {
	sorted := slices.Sorted(slices.Values(valued))
	for _, r := range asked {
		from := r.From
		for _, v := range sorted {
			if v < from || v > r.To {
				continue
			}
			if v > from {
				runs = addAnswer(runs, from, shift(v, -1), at)
			}
			from = shift(v, 1)
		}
		if from <= r.To {
			runs = addAnswer(runs, from, r.To, at)
		}
	}
	return runs
}

// addAnswer adds an empty answer at at for the days from to through, splitting the records at its ends.
func addAnswer(runs []EmptyRun, from, through contracts.Day, at time.Time) []EmptyRun {
	day := utcDate(at)
	var out []EmptyRun
	next := from // the first day of the answer that no record has taken yet
	fresh := func(to contracts.Day) {
		if next <= to {
			out = append(out, EmptyRun{From: next, Through: to, Tries: 1, Day: day, At: at})
		}
	}
	for _, r := range runs {
		if r.Through < from || r.From > through {
			out = append(out, r)
			continue
		}
		if r.From < from {
			head := r
			head.Through = shift(from, -1)
			out = append(out, head)
		}
		hit := r
		hit.From, hit.Through = max(r.From, from), min(r.Through, through)
		fresh(shift(hit.From, -1))
		if hit.Day != day {
			hit.Tries, hit.Day = hit.Tries+1, day
		}
		hit.At = at
		out = append(out, hit)
		next = shift(hit.Through, 1)
		if r.Through > through {
			tail := r
			tail.From = shift(through, 1)
			out = append(out, tail)
		}
	}
	fresh(through)
	slices.SortFunc(out, func(a, b EmptyRun) int { return cmp.Compare(a.From, b.From) })
	return joined(out)
}

// joined makes one record of neighbours that say the same.
func joined(runs []EmptyRun) []EmptyRun {
	var out []EmptyRun
	for _, r := range runs {
		if n := len(out); n > 0 && shift(out[n-1].Through, 1) == r.From &&
			out[n-1].Tries == r.Tries && out[n-1].Day == r.Day && out[n-1].At.Equal(r.At) {
			out[n-1].Through = r.Through
			continue
		}
		out = append(out, r)
	}
	return out
}

func utcDate(t time.Time) contracts.Day { return contracts.Day(t.UTC().Format(time.DateOnly)) }

// shift returns the calendar day n days after d.
func shift(d contracts.Day, n int) contracts.Day {
	t, err := time.Parse(time.DateOnly, string(d))
	if err != nil {
		return ""
	}
	return contracts.Day(t.AddDate(0, 0, n).Format(time.DateOnly))
}
