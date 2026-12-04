// Package completeness is the one place that defines what "observed", "data date" and "valid" mean, and the pure
// function Gaps that turns a dataset contract and the stored observations into the missing keys
// (docs/design/data-completeness.md, docs/GLOSSARY.md "Data completeness"). Every layer imports these types and
// defines none of its own. It reads no ledger and no database: callers pass the stored rows in.
package completeness

import (
	"errors"
	"fmt"
	"sort"
	"time"
)

// ObservationDay is the day a value is about (the day of the bar, the observation date of a series, the first day of
// an observation month), written YYYY-MM-DD with no zone. It is not the day it was fetched or published.
type ObservationDay string

// Time returns midnight UTC of the day, and false when the day is not a valid YYYY-MM-DD date.
func (d ObservationDay) Time() (time.Time, bool) {
	t, err := time.Parse(time.DateOnly, string(d))
	return t, err == nil
}

// AddDays returns the day n calendar days later (earlier when n is negative); an invalid day is returned unchanged.
func (d ObservationDay) AddDays(n int) ObservationDay {
	t, ok := d.Time()
	if !ok {
		return d
	}
	return ObservationDay(t.AddDate(0, 0, n).Format(time.DateOnly))
}

// Currency is the currency of a stored amount: USD or JPY. The decision currency is USD (ADR 0004).
type Currency string

// The currencies of the stored amounts.
const (
	USD Currency = "USD"
	JPY Currency = "JPY"
)

// AccountScope says whose data a dataset holds: the market (no account), one account, or the household.
type AccountScope string

// The account scopes.
const (
	ScopeMarket    AccountScope = "market"
	ScopeAccount   AccountScope = "account"
	ScopeHousehold AccountScope = "household"
)

// ZoneName is an IANA zone name used by a rule of this package.
type ZoneName string

// The zones of the glossary: timestamps are stored in UTC and shown (and expiries counted) in US/Eastern.
const (
	ZoneStorage ZoneName = "UTC"
	ZoneDisplay ZoneName = "America/New_York"
)

// Source names where a raw observation came from, for example "fred", "yfinance", "ibkr_gateway", "ibkr_flex".
type Source string

// Status is the state of a stored observation.
type Status string

// The statuses of a stored observation.
const (
	// StatusOK is a row that holds a value.
	StatusOK Status = "ok"
	// StatusMissing is a row that records an attempt that returned nothing; it is never a value.
	StatusMissing Status = "missing"
	// StatusSourceAbsent is a row that records that the source does not publish a value for the day; it needs Evidence.
	StatusSourceAbsent Status = "source_absent"
)

// Key addresses one canonical observation: (dataset, subject, observation day). Subject is the symbol, series id or
// account; it is empty for a dataset that has none. The source is not part of the key: the derived view of several
// sources is one row per key.
type Key struct {
	Dataset string
	Subject string
	Day     ObservationDay
}

// Evidence proves a source_absent row: the source answered a request for the range [From, To] and the answer holds no
// point on the day. A row without it is an empty answer, not an absence.
type Evidence struct {
	Source Source
	From   ObservationDay
	To     ObservationDay
}

// Covers reports whether the answered range includes the day.
func (e Evidence) Covers(day ObservationDay) bool {
	return e.From != "" && e.To != "" && e.From <= day && day <= e.To
}

// Stored is one raw observation as the store holds it, one row per source.
type Stored struct {
	Key       Key
	Source    Source
	FetchedAt time.Time
	Status    Status
	// Value is the raw value as the source gave it; empty when there is none.
	Value string
	// Revised marks a value that replaced an earlier one of the same source.
	Revised  bool
	Evidence *Evidence
}

// ValidValue is a stored row that passed the contract's Valid: the canonical value of its key.
type ValidValue struct {
	Key    Key
	Source Source
	Value  string
}

// DefaultValid is the glossary rule of a valid value: a non-empty value in a row with status ok. A contract may
// declare a stricter Valid (a positive price, for example); none may declare a looser one.
func DefaultValid(s Stored) bool {
	return s.Status == StatusOK && s.Value != ""
}

// DataDate is the newest observation day that has a valid value, or "" when there is none. It is what a page shows
// as the date of its data.
func DataDate(valid []ValidValue) ObservationDay {
	var newest ObservationDay
	for _, v := range valid {
		if v.Key.Day > newest {
			newest = v.Key.Day
		}
	}
	return newest
}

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

// Calendar lists the days a dataset expects an observation and counts sessions for the publish lag.
type Calendar interface {
	// Sessions returns the session days in [from, to], ascending.
	Sessions(from, to ObservationDay) []ObservationDay
	// Shift returns the session n sessions after day (day itself need not be a session); n is at least 0.
	Shift(day ObservationDay, n int) ObservationDay
}

// FuncCalendar is a Calendar made of two functions, for a caller that owns the session data (cmd/ot adapts the
// session calendar of the clock with it). A nil function gives no session and an unchanged day.
type FuncCalendar struct {
	SessionsFn func(from, to ObservationDay) []ObservationDay
	ShiftFn    func(day ObservationDay, n int) ObservationDay
}

// Sessions implements Calendar.
func (c FuncCalendar) Sessions(from, to ObservationDay) []ObservationDay {
	if c.SessionsFn == nil {
		return nil
	}
	return c.SessionsFn(from, to)
}

// Shift implements Calendar.
func (c FuncCalendar) Shift(day ObservationDay, n int) ObservationDay {
	if c.ShiftFn == nil {
		return day
	}
	return c.ShiftFn(day, n)
}

// WeekdayCalendar is the calendar of Monday to Friday, used by series that publish on every business day.
type WeekdayCalendar struct{}

func isWeekday(t time.Time) bool {
	return t.Weekday() != time.Saturday && t.Weekday() != time.Sunday
}

// Sessions implements Calendar.
func (WeekdayCalendar) Sessions(from, to ObservationDay) []ObservationDay {
	a, okA := from.Time()
	b, okB := to.Time()
	if !okA || !okB {
		return nil
	}
	var out []ObservationDay
	for t := a; !t.After(b); t = t.AddDate(0, 0, 1) {
		if isWeekday(t) {
			out = append(out, ObservationDay(t.Format(time.DateOnly)))
		}
	}
	return out
}

// Shift implements Calendar.
func (WeekdayCalendar) Shift(day ObservationDay, n int) ObservationDay {
	t, ok := day.Time()
	if !ok {
		return day
	}
	for n > 0 {
		t = t.AddDate(0, 0, 1)
		if isWeekday(t) {
			n--
		}
	}
	return ObservationDay(t.Format(time.DateOnly))
}

// GapState says what a collector may do with a gap.
type GapState string

// The states of a gap.
const (
	// GapPending is a key still inside its maximum publish lag: ask, back off, do not report it as late.
	GapPending GapState = "pending"
	// GapOverdue is a key past its lag with no proof of absence: keep backing off and show it on the page; it is
	// never given up because the source answered empty.
	GapOverdue GapState = "overdue"
	// GapAbandoned is a key past its lag with source_absent evidence that covers the day. It is not requested; a
	// valid value that appears later removes the gap.
	GapAbandoned GapState = "abandoned"
)

// Gap is one expected observation that has no valid value.
type Gap struct {
	Key      Key
	State    GapState
	Evidence *Evidence
}

// Requestable reports whether a catch-up, repair or backfill should ask the source for the gap now.
func (g Gap) Requestable() bool { return g.State != GapAbandoned }

// Gaps is the pure function of the design: expected observations minus the valid values among stored. A row of any
// source counts (the derived view of a key is complete when one source has a value), and no ledger is read: an
// attempt, a backoff or an old completion mark changes nothing here. The result is sorted by subject then day.
func Gaps(c Contract, asOf ObservationDay, stored []Stored) []Gap {
	valid := c.Valid
	if valid == nil {
		valid = DefaultValid
	}
	have := make(map[Key]bool, len(stored))
	absent := make(map[Key]*Evidence)
	for i := range stored {
		s := stored[i]
		switch {
		case valid(s):
			have[s.Key] = true
		case s.Status == StatusSourceAbsent && s.Evidence != nil && s.Evidence.Covers(s.Key.Day):
			absent[s.Key] = s.Evidence
		}
	}
	var out []Gap
	for _, k := range ExpectedKeys(c, asOf) {
		if have[k] {
			continue
		}
		out = append(out, Gap{Key: k, State: stateOf(c, asOf, k, absent[k]), Evidence: absent[k]})
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].Key, out[j].Key
		if a.Subject != b.Subject {
			return a.Subject < b.Subject
		}
		return a.Day < b.Day
	})
	return out
}

// stateOf applies the give-up rule: only evidence plus a day past the maximum publish lag abandons a key.
func stateOf(c Contract, asOf ObservationDay, k Key, ev *Evidence) GapState {
	deadline := c.Deadline(k.Day)
	if deadline == "" || asOf <= deadline {
		return GapPending
	}
	if ev != nil {
		return GapAbandoned
	}
	return GapOverdue
}

// LagKind says how a maximum publish lag is counted.
type LagKind string

// The ways to count a lag.
const (
	// LagSessions counts N sessions of the contract's calendar after the observation day.
	LagSessions LagKind = "sessions"
	// LagRelease counts N sessions after the release date of the observation; with no release date known it falls
	// back to FallbackDays calendar days after the end of the observation month.
	LagRelease LagKind = "release"
)

// Lag is a maximum publish lag: the time after which a value that has not appeared is overdue.
type Lag struct {
	Kind         LagKind
	N            int
	FallbackDays int
}

// Class names a row of the default table of maximum publish lags.
type Class string

// The classes of the default table (docs/design/data-completeness.md, Decision 4).
const (
	ClassFREDDaily   Class = "fred_daily"
	ClassFREDWeekly  Class = "fred_weekly"
	ClassFREDMonthly Class = "fred_monthly"
	ClassBars        Class = "bars"
	ClassGatewaySnap Class = "ibkr_gateway_snapshot"
	ClassFlex        Class = "ibkr_flex"
	ClassOptionEOD   Class = "option_eod"
	ClassDerived     Class = "derived"
)

// DefaultMaxPublishLag is the default table; the only place its numbers are written. ClassDerived has no row of its
// own: a derived dataset takes the lag of its latest input (see Contract.Lag), and ok is false for it and for an
// unknown class.
func DefaultMaxPublishLag(c Class) (Lag, bool) {
	switch c {
	case ClassFREDDaily:
		return Lag{Kind: LagSessions, N: 5}, true
	case ClassFREDWeekly:
		return Lag{Kind: LagSessions, N: 10}, true
	case ClassFREDMonthly:
		return Lag{Kind: LagRelease, N: 5, FallbackDays: 60}, true
	case ClassBars, ClassFlex, ClassOptionEOD:
		return Lag{Kind: LagSessions, N: 3}, true
	case ClassGatewaySnap:
		return Lag{Kind: LagSessions, N: 1}, true
	case ClassDerived:
		return Lag{}, false
	}
	return Lag{}, false
}

// deadline is the last day a value for day may still be on its way; after it the key is overdue.
func (l Lag) deadline(cal Calendar, day ObservationDay, release ObservationDay) ObservationDay {
	if l.Kind == LagRelease {
		if release != "" {
			return cal.Shift(release, l.N)
		}
		return monthEnd(day).AddDays(l.FallbackDays)
	}
	return cal.Shift(day, l.N)
}

func monthEnd(day ObservationDay) ObservationDay {
	t, ok := day.Time()
	if !ok {
		return day
	}
	first := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
	return ObservationDay(first.AddDate(0, 1, -1).Format(time.DateOnly))
}
