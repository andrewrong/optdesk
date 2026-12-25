package today_page

import (
	"context"
	"time"

	ls "github.com/andrewrong/optdesk/internal/compute/liquiditystateapi"
	"github.com/andrewrong/optdesk/internal/compute/sectortrendapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// Input is what Build needs. Each provider reads the data of one block on its own, so a failure shows in that
// block only. A nil provider reads nothing and the block says so.
type Input struct {
	Now   time.Time // built_at, in the owner's zone
	Today contracts.Day

	Macro     func(context.Context) (Macro, error)
	Sectors   func(context.Context) (Sectors, error)
	Trend     func(context.Context) (sectortrendapi.Result, error)
	Companies func(context.Context) ([]Company, error)
	Account   func(context.Context) (Account, error)
	Coming    func(context.Context) (Coming, error)
	// Sessions are the days of the US market calendar from Today on; without them the date line has no
	// closure.
	Sessions func(context.Context) ([]contracts.SessionDay, error)
}

// Move is the newest level of a series in percent and its change over the last five observations, in points.
type Move struct {
	Level, Change float64
	Day           contracts.Day
}

// Vix is the VIX level and its ratio to the three-month VIX.
type Vix struct {
	Level, Ratio float64
	Day          contracts.Day
}

// SP500 is the distance of the index from the highest close of the last 60 sessions, in percent (0 or below).
// Week is the change over five sessions in percent; VsMean200 the distance from the 200-day mean in percent.
type SP500 struct {
	Below           float64
	HighDay, Day    contracts.Day
	Week, VsMean200 *float64
}

// Overnight is SOFR, its gap to the reserve rate in points, and the state of the money market.
type Overnight struct {
	Rate, OverIORB float64
	State          ls.State
	Day            contracts.Day
}

// Macro are the five rows of the environment; a nil one has no data. HighYieldRank is the percentile of the
// newest high-yield spread since HighYieldSince.
type Macro struct {
	Treasury, HighYield *Move
	HighYieldRank       *float64
	HighYieldSince      contracts.Day
	Vix                 *Vix
	SP500               *SP500
	Overnight           *Overnight
}

// Sector is the 21-session change of one sector fund minus that of the S&P 500, in points.
type Sector struct {
	Name string
	Gap  float64
}

// Sectors are the sector funds that have a figure and the last day of the closes.
type Sectors struct {
	Funds []Sector
	Day   contracts.Day
}

// Lines are the price lines of a valuation.
type Lines struct{ BuyHigh, FairLow, FairHigh, Trim float64 }

// Company is one followed company.
type Company struct {
	Key, Name, Currency string
	Close               float64 // 0 when there is no close
	CloseDay            contracts.Day
	FiveDay             *float64      // percent change over five sessions
	Held                bool          // the family holds it
	Earnings            contracts.Day // next report day, "" when none is known
	Valued              contracts.Day // version date of the valuation, "" when there is none
	Stale               bool          // the valuation is older than the newest report
	Report              contracts.Day // filing day of the newest report
	RevenueYoY          *float64      // percent, of the newest quarter
	Lines               *Lines
}

// Decision is one thing to handle. Act marks one that needs a decision.
type Decision struct {
	Act           bool
	Title, Detail string
}

// Structure is an option structure to decide. Terms are its legs, such as "300 put"; Why is the reason it is
// listed; Account is "" for the main account.
type Structure struct {
	Symbol, Kind, Why, Account string
	Terms                      []string
	Expiry                     contracts.Day // the earliest of the legs
}

// CashAfter is what is left after every sold put is assigned, as the family page counts it, in USD. Sgov is the
// value of the SGOV held, not part of the family page's cash. Reason says why there is no figure.
type CashAfter struct {
	Total, Sgov float64
	// Text is the total as the family page writes it, "" when it gave none.
	Text     string
	CashOnly bool // the total leaves margin accounts out
	NoSgov   bool // the value of the SGOV could not be read and is not counted
	Reason   string
}

// Account is what there is to handle and the cash after assignment.
type Account struct {
	Items []Decision
	Cash  CashAfter
}

// Event is one day of the calendar: a kind of the macro events, or the report of a held company.
type Event struct {
	Day     contracts.Day
	Kind    string // "" for a report
	Company string // the company of a report
}

// Coming are the events of the next days and whether a held name trades in yen. NoReports says that the
// companies could not be read, so the report days are missing.
type Coming struct {
	Events     []Event
	HoldsJapan bool
	NoReports  bool
}
