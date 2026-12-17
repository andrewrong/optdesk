// Package optionresultapi declares the review of the closed option positions of one alias: the result by
// underlying, the win rate, the closed trades of the last 180 days and the comparison of an early close with
// holding to expiry. Declarations only; money is decimal text, no float, no clock, no I/O.
package optionresultapi

import (
	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// SmallSample is the number of closed positions below which the win rate is marked as a small sample.
const SmallSample = 20

// TradeDays is how many days back from AsOf the closed trades are listed.
const TradeDays = 180

// CloseKey names the close of an underlying on a day.
type CloseKey struct {
	Underlying string
	Day        contracts.Day
}

// Input is the input of Summarise. Closes holds the close of the underlying on the expiry day of the
// positions that were closed early; a key that is absent is a gap.
type Input struct {
	Positions []compute.LedgerPosition
	Closes    map[CloseKey]string
	AsOf      contracts.Day
}

// UnderlyingRow is the closed result of one underlying in one currency: Count closed positions, Premium
// opened and Realized.
type UnderlyingRow struct {
	Underlying, Currency string
	Count                int
	Premium, Realized    string
}

// WinRate is the share of closed positions with a realized result above zero. Rate is a 6-place ratio, empty
// when Closed is 0; Small is true when Closed is below SmallSample.
type WinRate struct {
	Closed, Wins int
	Rate         string
	Small        bool
}

// Trade is one closed position of the last TradeDays days.
type Trade struct {
	Underlying, Right, Strike, Expiry string
	OpenedOn, ClosedOn                contracts.Day
	Ending                            string
	Currency, Premium, Realized       string
}

// EarlyTrade compares one sold option closed before its expiry with holding it. Gap is true when the close of the
// underlying on the expiry day is absent: the other figures are then empty. Hold is premium minus intrinsic
// value; Diff is Realized minus Hold, above zero when closing early earned more.
type EarlyTrade struct {
	Underlying, Right, Strike, Expiry string
	ClosedOn                          contracts.Day
	Currency, Realized                string
	Close, Intrinsic, Hold, Diff      string
	Gap                               bool
}

// EarlyTotal is the sum of Diff of the compared trades of one currency; gaps are not in it.
type EarlyTotal struct {
	Currency string
	Count    int
	Diff     string
}

// EarlyVsHold is the comparison; it is empty when no position was closed early before an expiry that is past.
type EarlyVsHold struct {
	Trades []EarlyTrade
	Totals []EarlyTotal
	Gaps   int
}

// Review is the result of Summarise.
type Review struct {
	ByUnderlying []UnderlyingRow
	WinRate      WinRate
	Trades       []Trade
	EarlyVsHold  EarlyVsHold
}

// Reviewer summarises the closed positions purely.
type Reviewer interface {
	Summarise(Input) Review
}

// NewReviewerFunc builds a Reviewer.
type NewReviewerFunc func() Reviewer
