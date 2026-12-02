// Package completeness is the one place that defines what "observed", "data date" and "valid" mean, and the pure
// function Gaps that turns a dataset contract and the stored observations into the missing keys
// (docs/design/data-completeness.md, docs/GLOSSARY.md "Data completeness"). Every layer imports these types and
// defines none of its own. It reads no ledger and no database: callers pass the stored rows in.
package completeness

import "time"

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
