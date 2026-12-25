package fillprogress

import (
	"cmp"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// emptyTriesToSkip is the number of days with an empty answer after which a gap with later values is passed (a
// trial value).
const emptyTriesToSkip = 2

// longEmptyTries is the number of days with an empty answer after which a gap with no later value is asked only every
// longEmptyEveryDays days: the subject is halted or delisted (trial values).
const (
	longEmptyTries     = 5
	longEmptyEveryDays = 7
)

// backoff is the wait after the first, second, third and every later failure (trial values).
var backoff = [...]time.Duration{time.Hour, 4 * time.Hour, 24 * time.Hour, 7 * 24 * time.Hour}

// Plan gives the new progress of p and the ranges to request. expected are the days the subject should have,
// ascending and only up to the day that is due; valued are the days that have a valid value.
func Plan(p Progress, expected, valued []contracts.Day, now time.Time) (Progress, []Range) {
	have, skipped := daySet(valued), daySet(p.Skipped)
	var last contracts.Day
	if len(valued) > 0 {
		last = slices.Max(valued)
		// Before any request the stored data gives the start. After one, the days before the first value need an
		// answer of the source first (Answered, or the skip below).
		if p.StartDay == "" && p.GapFrom == "" {
			p.StartDay = slices.Min(valued)
		}
	}
	open := daysFrom(expected, p.StartDay, p.DoneThrough)
	p.EmptyRuns = emptyRuns(p)
	if confirmed := confirmedEmpty(p.EmptyRuns, open, have, skipped, last); len(confirmed) > 0 {
		p.Skipped = append(slices.Clone(p.Skipped), confirmed...)
		slices.Sort(p.Skipped)
		for _, d := range confirmed {
			skipped[d] = true
		}
	}
	missing := func(d contracts.Day) bool { return !have[d] && !skipped[d] }
	prevGap := p.GapFrom
	p.GapFrom = ""
	var ranges []Range
	joins := false // the previous expected day is in the last range
	for _, d := range open {
		if !missing(d) {
			if p.GapFrom == "" {
				p.DoneThrough = d
			}
			joins = false
			continue
		}
		if p.GapFrom == "" {
			p = setGap(p, d, prevGap)
		}
		if held(p, d, now) || waitsWeek(mirror(p), valued, now) || waitsAfterEmpty(p.EmptyRuns, d, last, now) {
			joins = false
			continue
		}
		ranges = addDay(ranges, p, d, joins)
		joins = true
	}
	if p.StartDay == "" {
		p.StartDay = startOnceSkipped(expected, p.Skipped, valued)
	}
	if p.GapFrom == "" {
		p = clearFailures(setGap(p, "", prevGap))
	}
	p.EmptyRuns = after(p.EmptyRuns, p.DoneThrough)
	p = mirror(p)
	p.UpdatedAt = now
	return p, ranges
}

// confirmedEmpty are the days of open that are passed: without a value, answered empty on emptyTriesToSkip days and
// followed by a value (last is the newest day with one).
func confirmedEmpty(runs []EmptyRun, open []contracts.Day, have, skipped map[contracts.Day]bool, last contracts.Day,
) []contracts.Day {
	var out []contracts.Day
	for _, d := range open {
		if run, ok := runOf(runs, d); ok && run.Tries >= emptyTriesToSkip && d < last && !have[d] && !skipped[d] {
			out = append(out, d)
		}
	}
	return out
}

// setGap records d (empty: none) as the first gap. When it is not prevGap, the failure count and the
// next try of the old gap are dropped. A new gap that failed on its own keeps that backoff. When the new gap lies
// within the days the old gap asked for, TriedThrough stays with no next try: it holds nothing and still bounds the
// new days' backoff from below.
func setGap(p Progress, d, prevGap contracts.Day) Progress {
	p.GapFrom = d
	if d == prevGap {
		return p
	}
	switch {
	case d <= p.TriedThrough:
		p.FailCount, p.NextTryAt = 0, time.Time{}
		if p.NewFailCount == 0 {
			p.LastError = ""
		}
	case d <= p.NewTriedThrough:
		p.TriedThrough, p.NextTryAt, p.FailCount = p.NewTriedThrough, p.NewNextTryAt, p.NewFailCount
		p.NewTriedThrough, p.NewNextTryAt, p.NewFailCount = "", time.Time{}, 0
	default:
		p = clearFailures(p)
	}
	return p
}

// addDay adds d to the last range when joins says d follows it and p lets the two share a request.
func addDay(ranges []Range, p Progress, d contracts.Day, joins bool) []Range {
	if joins && !apart(p, ranges[len(ranges)-1].To, d) {
		ranges[len(ranges)-1].To = d
		return ranges
	}
	return append(ranges, Range{From: d, To: d})
}

// failed reports whether a failure is on record that holds, or held, some days apart from the others.
func failed(p Progress) bool { return p.FailCount > 0 || p.NewTriedThrough != "" }

// apart reports whether d must not share a range with prev: a failed request asked for prev and not for d, so d does
// not inherit its backoff.
func apart(p Progress, prev, d contracts.Day) bool {
	return failed(p) && prev <= p.TriedThrough && d > p.TriedThrough
}

// LongEmpty reports whether the gap of p was answered empty on so many days, with no value after it, that it is asked
// only weekly; valued are the days that have a value. The data is missing from GapFrom on.
func LongEmpty(p Progress, valued []contracts.Day) bool {
	return p.GapFrom != "" && p.EmptyTries >= longEmptyTries &&
		!slices.ContainsFunc(valued, func(d contracts.Day) bool { return d >= p.GapFrom })
}

// waitsWeek reports whether the next weekly ask of a long empty gap is still to come.
func waitsWeek(p Progress, valued []contracts.Day, now time.Time) bool {
	if !LongEmpty(p, valued) {
		return false
	}
	next := p.LastTryAt.UTC().Truncate(24*time.Hour).AddDate(0, 0, longEmptyEveryDays)
	return now.Before(next)
}

// held reports whether the backoff of a failed request still holds d.
func held(p Progress, d contracts.Day, now time.Time) bool {
	if d <= p.TriedThrough {
		return now.Before(p.NextTryAt)
	}
	return d <= p.NewTriedThrough && now.Before(p.NewNextTryAt)
}

// startOnceSkipped returns the first day of valued when every expected day before it is in skipped, else empty.
func startOnceSkipped(expected, skipped, valued []contracts.Day) contracts.Day {
	if len(valued) == 0 {
		return ""
	}
	first := slices.Min(valued)
	for _, d := range expected {
		if d < first && !slices.Contains(skipped, d) {
			return ""
		}
	}
	return first
}

// daysFrom returns the days of expected that are not before start and are after done.
func daysFrom(expected []contracts.Day, start, done contracts.Day) []contracts.Day {
	var out []contracts.Day
	for _, d := range expected {
		if d >= start && d > done {
			out = append(out, d)
		}
	}
	return out
}

// Answered records that the source answered the request for asked at at, with or without values; valued are the
// days that have a valid value once the answer is stored. Every day of asked without a value counts the UTC day of at
// once as a day with an empty answer (EmptyRuns). An answer that covers GapFrom ends the backoff. An answer for other
// days only ends the new days' backoff and leaves the gap's backoff as it is.
func Answered(p Progress, asked []Range, valued []contracts.Day, at time.Time) Progress {
	runs := emptyRuns(p) // before LastTryAt moves: it dates the record of an old row
	p.LastTryAt, p.UpdatedAt = at, at
	p.EmptyRuns = countEmpty(runs, asked, valued, at)
	p = mirror(p)
	if !covers(asked, p.GapFrom) {
		p.NewTriedThrough, p.NewNextTryAt, p.NewFailCount = "", time.Time{}, 0
		return p
	}
	p = clearFailures(p)
	// One answer that covers the gap and brought the first value says the earlier days do not exist.
	if p.StartDay == "" && len(valued) > 0 {
		first := slices.Min(valued)
		if slices.ContainsFunc(asked, func(r Range) bool { return r.From <= p.GapFrom && first <= r.To }) {
			p.StartDay = first
		}
	}
	return p
}

// Failed records that the request for asked failed at at with msg; pass all ranges of the request in one call, or
// call it once per range that failed. The days asked for are held until their next try. After an earlier failure the
// days after TriedThrough are new: they count and wait on their own (NewFailCount, NewNextTryAt) and do not take the
// gap's. Without an earlier failure all days asked for in one call share the gap's first wait.
func Failed(p Progress, asked []Range, at time.Time, msg string) Progress {
	p.LastTryAt, p.UpdatedAt, p.LastError = at, at, msg
	var through contracts.Day
	for _, r := range asked {
		through = max(through, r.To)
	}
	if p.GapFrom != "" && !covers(asked, p.GapFrom) {
		// The gap's time also bounds the new days' backoff from below: when it holds nothing, move it up to them.
		if !at.Before(p.NextTryAt) {
			p.TriedThrough = max(p.TriedThrough, dayBefore(asked))
		}
		return failedNew(p, at, through)
	}
	split := failed(p)
	p.FailCount++
	p.NextTryAt = at.Add(wait(p.FailCount))
	switch {
	case at.Before(p.NewNextTryAt) && !covers(asked, p.NewTriedThrough):
		return failedAroundHeld(p, asked, at, through)
	case !split:
		p.TriedThrough = max(p.TriedThrough, through)
	case through > p.TriedThrough:
		return failedNew(p, at, through)
	}
	return p
}

// failedNew counts a failure of the days after TriedThrough up to through.
func failedNew(p Progress, at time.Time, through contracts.Day) Progress {
	p.NewTriedThrough = max(p.NewTriedThrough, through)
	p.NewFailCount++
	p.NewNextTryAt = at.Add(wait(p.NewFailCount))
	return p
}

// failedAroundHeld is the failure of a request for the gap that left out new days still held on their own. The gap's
// backoff stops before them; the days asked for after them wait with them, at least the first wait.
func failedAroundHeld(p Progress, asked []Range, at time.Time, through contracts.Day) Progress {
	for _, r := range asked {
		if r.To < p.NewTriedThrough {
			p.TriedThrough = max(p.TriedThrough, r.To)
		}
	}
	if through > p.NewTriedThrough {
		p.NewTriedThrough = through
		if first := at.Add(wait(1)); first.After(p.NewNextTryAt) {
			p.NewNextTryAt = first
		}
	}
	return p
}

// dayBefore returns the calendar day before the first day of asked.
func dayBefore(asked []Range) contracts.Day {
	first := slices.MinFunc(asked, func(a, b Range) int { return cmp.Compare(a.From, b.From) }).From
	d, err := time.Parse(time.DateOnly, string(first))
	if err != nil {
		return ""
	}
	return contracts.Day(d.AddDate(0, 0, -1).Format(time.DateOnly))
}

// wait is the backoff after the given number of failures.
func wait(failures int) time.Duration { return backoff[min(failures, len(backoff))-1] }

func clearFailures(p Progress) Progress {
	p.FailCount, p.LastError, p.NextTryAt, p.TriedThrough = 0, "", time.Time{}, ""
	p.NewFailCount, p.NewNextTryAt, p.NewTriedThrough = 0, time.Time{}, ""
	return p
}

func covers(ranges []Range, d contracts.Day) bool {
	return slices.ContainsFunc(ranges, func(r Range) bool { return r.From <= d && d <= r.To })
}

func daySet(days []contracts.Day) map[contracts.Day]bool {
	out := make(map[contracts.Day]bool, len(days))
	for _, d := range days {
		out[d] = true
	}
	return out
}
