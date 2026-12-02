package completeness

import "time"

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
