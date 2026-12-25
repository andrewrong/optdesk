// Package company_page builds page.company_page.v1: one company, what answers "is it worth buying".
// Every number comes from a calculator it is given; the builder picks, compares and writes texts.
// It reads the chosen company only, and no option chain.
package company_page

import (
	"context"
	"time"

	"github.com/andrewrong/optdesk/internal/compute/cashvalueapi"
	"github.com/andrewrong/optdesk/internal/compute/companydataapi"
	"github.com/andrewrong/optdesk/internal/compute/companyhealthapi"
	"github.com/andrewrong/optdesk/internal/compute/pepbapi"
	"github.com/andrewrong/optdesk/internal/compute/valuelinesapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/underlying"
	"github.com/andrewrong/optdesk/internal/store/valuation"
)

// Resolved is what the valuation chain gives one company: its lines, the band and the close used.
type Resolved struct {
	Lines    valuelinesapi.Lines
	Band     valuelinesapi.Band
	Close    string
	CloseDay contracts.Day
}

// FilingReader reads the newest 10-Q or 10-K filing day of each subject.
type FilingReader interface {
	LatestQuarterFiled(ctx context.Context, source string, subjects []string, cutoff contracts.Day) (map[string]contracts.Day, error)
}

// EarningsReader reads the announced report dates of one issuer.
type EarningsReader interface {
	EarningsDates(ctx context.Context, issuer string, from, to contracts.Day) ([]contracts.EarningsDate, error)
}

// SeriesReader reads the points of one macro series.
type SeriesReader interface {
	SeriesPoints(ctx context.Context, seriesID string, from, to contracts.Day) ([]contracts.SeriesPoint, error)
}

// Input is what Build reads. A nil reader is a block with its reason; Underlyings and the
// functions are required.
type Input struct {
	Now   time.Time
	Today contracts.Day
	Key   string // the name_key of settings.underlying, "" for none

	Underlyings underlying.Reader
	Valuation   valuation.Reader
	// Bars gives the stored traded-price bars of one symbol, ascending by day.
	Bars     func(ctx context.Context, symbol string, from, to contracts.Day) ([]contracts.PriceBar, error)
	Facts    companydataapi.PeriodFactReader
	Filings  FilingReader
	Earnings EarningsReader
	Series   SeriesReader

	Quarters companydataapi.Calculator
	Lines    valuelinesapi.Calculator
	// Resolve is the valuation page's chain from a stored review to the lines.
	Resolve func(ctx context.Context, e valuation.Entry, st valuation.State, day contracts.Day) (*Resolved, error)
	// Stale is the valuation page's judgement of a version date against the newest filing day.
	Stale      func(version, filed contracts.Day) bool
	Health     companyhealthapi.ComputeFunc
	Cash       cashvalueapi.ComputeFunc
	CashParams cashvalueapi.Params
	PE         pepbapi.BuildFunc
}
