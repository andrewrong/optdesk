// Package contracts owns the records, the job contract and the typed errors that the modules share.
package contracts

import (
	"context"

	"github.com/andrewrong/optdesk/internal/contracts/gen"
)

// SessionDay is the record of dataset master.session_day r1, generated from contracts/datasets.
type SessionDay = gen.SessionDay

// SeriesPoint is the record of dataset obs.series_point r1, generated from contracts/datasets.
type SeriesPoint = gen.SeriesPoint

// OptionEod is the record of dataset obs.option_eod r1, generated from contracts/datasets.
type OptionEod = gen.OptionEod

// QuoteSnapshot is the record of dataset obs.quote_snapshot r1, generated from contracts/datasets.
type QuoteSnapshot = gen.QuoteSnapshot

// FundamentalFact is the record of dataset obs.fundamental_fact r2, generated from contracts/datasets.
type FundamentalFact = gen.FundamentalFact

// OptionCandidate is the record of dataset candidates.option_candidate r1, generated from contracts/datasets.
type OptionCandidate = gen.OptionCandidate

// StrategyResult is the record of dataset strategy.result r1, generated from contracts/datasets.
type StrategyResult = gen.StrategyResult

// EarningsDate is the record of dataset obs.earnings_date r1, generated from contracts/datasets.
type EarningsDate = gen.EarningsDate

// SeriesUnit is the unit enum of obs.series_point r1.
type SeriesUnit = gen.SeriesUnit

// Day is a calendar date in the form YYYY-MM-DD; no zone is implied.
type Day string

// ErrorKind classifies a TypedError.
type ErrorKind string

// The kinds of a TypedError.
const (
	Retryable       ErrorKind = "retryable"
	Permanent       ErrorKind = "permanent"
	UnknownCalendar ErrorKind = "unknown_calendar"
	NoValue         ErrorKind = "no_value"
)

// TypedError is an error with a kind; modules return only these across their interfaces.
type TypedError interface {
	error
	Kind() ErrorKind
}

// MissingInputError is the optional marker of a TypedError of kind Retryable: its key ended because an input it
// needs does not exist yet. The key stays open and a rerun makes it once the input is there, so a backfill does not
// take such an ending for a silent broker. Readers find it with errors.As.
type MissingInputError interface {
	TypedError
	MissingInput() bool
}

// ExpectedKey names one record a job is expected to deliver; runner treats both fields as opaque.
type ExpectedKey struct {
	DatasetID  string
	SubjectKey string
}

// JobResult is what Job.Run returns: records returned, records usable, and an error or nil.
type JobResult struct {
	Returned int
	Usable   int
	Err      TypedError
}

// Job is one unit of scheduled work for a session day.
type Job interface {
	// ID is the stable name of the job.
	ID() string
	// Plan returns the keys the job expects to deliver for day and a hash of that plan.
	Plan(ctx context.Context, day Day) (keys []ExpectedKey, planHash string, err error)
	// Run fetches and stores the records of keys for day.
	Run(ctx context.Context, day Day, keys []ExpectedKey) JobResult
}

// ReadingRecord is the record of dataset readings.reading r1, generated from contracts/datasets.
type ReadingRecord = gen.ReadingRecord

// PriceBar is the record of dataset obs.price_bar r1, generated from contracts/datasets.
type PriceBar = gen.PriceBar

// FxRate is the record of dataset obs.fx_rate r1, generated from contracts/datasets.
type FxRate = gen.FxRate

// DividendExpectation is the record of dataset obs.dividend_expectation r1, generated from contracts/datasets.
type DividendExpectation = gen.DividendExpectation

// OptionOpen is the record of dataset obs.option_open r1, generated from contracts/datasets.
type OptionOpen = gen.OptionOpen

// OptionOpenItem is the record of dataset plan.option_open_item r1, generated from contracts/datasets.
type OptionOpenItem = gen.OptionOpenItem

// OptionNotListed is the record of dataset master.option_not_listed r1, generated from contracts/datasets.
type OptionNotListed = gen.OptionNotListed

// SpotPrice is the record of dataset obs.spot_price r1, generated from contracts/datasets.
type SpotPrice = gen.SpotPrice
