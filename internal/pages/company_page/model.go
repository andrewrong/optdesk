// Package company_page builds page.company_page.v1: one company, what answers "is it worth buying".
// Every number comes from a calculator it is given; the builder picks, compares and writes texts.
// It reads the chosen company only, and no option chain.
package company_page

import (
	"context"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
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

// HoldingPut is one open short put of the company.
type HoldingPut = struct {
	Strike, Contracts string
}

// Holding is what the family holds of one company (household_page.Exposure, field by field).
type Holding struct {
	Reason, AfterReason      string
	Value, Share, AfterShare compute.FigureValue
	Quantity                 string
	Puts                     []HoldingPut
	Left                     int
	LeftNoRate               bool
	Unread                   int
	Closed                   []string
}

// PutContract is one short put the candidates page judges fit, with the texts and figures that page gives it.
type PutContract = struct {
	Strike, Premium        string // decimal text in the company currency; Premium is what one contract takes in
	Expiry, NextEarnings   contracts.Day
	Yield, YieldPct, Below string // the yield as the candidates page writes it, the same as a number, below spot
}

// PutsRead is what the candidate rows of one company give (option_candidates_page.CompanyPuts, field by field).
type PutsRead struct {
	Total       int    // stored short puts of the company on the data day
	Quote, Path string // where the quotes came from and when; the candidates page of the company
	Fits        []PutContract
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
	// Holdings reads what the family holds of the company that trades as symbols; nil is a block with its reason.
	Holdings func(ctx context.Context, symbols []string, day contracts.Day) (Holding, error)
	// Puts reads the candidate puts of the company that trades as symbols; nil is a block with its reason.
	Puts func(ctx context.Context, symbols []string, currency string, day contracts.Day) (PutsRead, error)
}
