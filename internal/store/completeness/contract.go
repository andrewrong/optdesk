package completeness

import (
	"errors"
	"fmt"
	"time"
)

// Frequency is how often a dataset has an observation.
type Frequency string

// The frequencies.
const (
	// Daily expects every session of the calendar.
	Daily Frequency = "daily"
	// Weekly expects the last session of each ISO week.
	Weekly Frequency = "weekly"
	// Monthly expects one observation per month, dated the first calendar day of the month.
	Monthly Frequency = "monthly"
)

// Subject is one symbol, series or account of a dataset with the days it exists: an account is expected from its
// opening day to its closing day, a symbol from its listing day.
type Subject struct {
	ID    string
	Start ObservationDay
	// End is the closing day (inclusive); empty while the subject is open.
	End ObservationDay
}

// Expected says which observations a dataset should have: calendar × frequency × subjects, from Start.
type Expected struct {
	Calendar  Calendar
	Frequency Frequency
	Subjects  []Subject
	// Start is the first observation day the dataset expects; it bounds the gaps of every subject.
	Start ObservationDay
}

// Fetch says how the source is asked for a missing key; the collector reads it, Gaps does not.
type Fetch struct {
	Source Source
	// ByPeriod means the source is asked for the observation period itself (a monthly series), so history can be
	// backfilled; false means it only gives the run day.
	ByPeriod bool
	// Backfillable is false for a source that gives only the present (live option snapshots).
	Backfillable bool
}

// Contract is the declaration of one dataset: what is expected, what counts as a value, how it is fetched, and the
// currency, account scope and zone its figures are in.
type Contract struct {
	Dataset  string
	Currency Currency
	Scope    AccountScope
	Zone     ZoneName
	Expected Expected
	// Valid decides whether a stored row is a value; nil means DefaultValid.
	Valid func(Stored) bool
	Fetch Fetch
	// Class selects the default maximum publish lag.
	Class Class
	// MaxPublishLag overrides the default of Class when set.
	MaxPublishLag *Lag
	// InputLags are the lags of the inputs of a ClassDerived dataset; its lag is the one with the latest deadline.
	InputLags []Lag
	// Releases maps an observation day to its release date, for LagRelease series.
	Releases map[ObservationDay]ObservationDay
}

// Validate reports a contract that cannot bound its gaps or cannot fetch.
func (c Contract) Validate() error {
	switch {
	case c.Dataset == "":
		return errors.New("contract has no dataset")
	case c.Expected.Calendar == nil:
		return fmt.Errorf("contract %s: no calendar", c.Dataset)
	case c.Expected.Frequency == "":
		return fmt.Errorf("contract %s: no frequency", c.Dataset)
	case c.Expected.Start == "":
		return fmt.Errorf("contract %s: no start day, so the gaps would be unbounded", c.Dataset)
	case c.Fetch.Source == "":
		return fmt.Errorf("contract %s: no fetch source", c.Dataset)
	}
	if _, ok := c.Expected.Start.Time(); !ok {
		return fmt.Errorf("contract %s: start day %q is not a date", c.Dataset, c.Expected.Start)
	}
	if _, ok := c.lags(); !ok {
		return fmt.Errorf("contract %s: no maximum publish lag for class %q", c.Dataset, c.Class)
	}
	return nil
}

func (c Contract) lags() ([]Lag, bool) {
	if c.MaxPublishLag != nil {
		return []Lag{*c.MaxPublishLag}, true
	}
	if c.Class == ClassDerived {
		return c.InputLags, len(c.InputLags) > 0
	}
	l, ok := DefaultMaxPublishLag(c.Class)
	return []Lag{l}, ok
}

// Lag returns the contract's maximum publish lag: the declared one, else the default of its class. For a derived
// dataset with no declared lag it is the input lag with the latest deadline for the day, so use Deadline.
func (c Contract) Lag() (Lag, bool) {
	ls, ok := c.lags()
	if !ok {
		return Lag{}, false
	}
	return ls[0], true
}

// Deadline is the last day a value for day may still be on its way; the zero day when the contract has no lag.
func (c Contract) Deadline(day ObservationDay) ObservationDay {
	ls, ok := c.lags()
	if !ok {
		return ""
	}
	var latest ObservationDay
	for _, l := range ls {
		if d := l.deadline(c.Expected.Calendar, day, c.Releases[day]); d > latest {
			latest = d
		}
	}
	return latest
}

func (e Expected) days(from, to ObservationDay) []ObservationDay {
	switch e.Frequency {
	case Weekly:
		return lastOfWeek(e.Calendar.Sessions(from, to))
	case Monthly:
		return monthStarts(from, to)
	case Daily:
		return e.Calendar.Sessions(from, to)
	}
	return e.Calendar.Sessions(from, to)
}

func lastOfWeek(sessions []ObservationDay) []ObservationDay {
	var out []ObservationDay
	var lastKey string
	for _, d := range sessions {
		t, _ := d.Time()
		y, w := t.ISOWeek()
		key := fmt.Sprintf("%d-%d", y, w)
		if key == lastKey && len(out) > 0 {
			out[len(out)-1] = d
			continue
		}
		out = append(out, d)
		lastKey = key
	}
	return out
}

func monthStarts(from, to ObservationDay) []ObservationDay {
	a, okA := from.Time()
	b, okB := to.Time()
	if !okA || !okB {
		return nil
	}
	var out []ObservationDay
	for t := time.Date(a.Year(), a.Month(), 1, 0, 0, 0, 0, time.UTC); !t.After(b); t = t.AddDate(0, 1, 0) {
		if !t.Before(a) {
			out = append(out, ObservationDay(t.Format(time.DateOnly)))
		}
	}
	return out
}

// ExpectedKeys returns the observations the dataset should have on asOf: every subject's days from the later of the
// contract start and the subject's start, to the earlier of asOf and the subject's end. It is a pure function.
func ExpectedKeys(c Contract, asOf ObservationDay) []Key {
	if c.Expected.Calendar == nil || c.Expected.Start == "" {
		return nil
	}
	var out []Key
	for _, s := range c.Expected.Subjects {
		from, to := max(c.Expected.Start, s.Start), asOf
		if s.End != "" && s.End < to {
			to = s.End
		}
		for _, d := range c.Expected.days(from, to) {
			out = append(out, Key{Dataset: c.Dataset, Subject: s.ID, Day: d})
		}
	}
	return out
}
