// Package option_notices_page builds the view model of the option notices page.
package option_notices_page

import (
	"context"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/bar"
	"github.com/andrewrong/optdesk/internal/store/mark"
)

// Config is what the option_notices_page builder needs besides the series reader.
type Config struct {
	RunID, BuildID, Scope string
	Zone                  *time.Location // generated_at is written in it; nil is an error of Build
	Main                  string         // the alias of the main account
	Aliases               []string       // the aliases to show, in order
	Account               store.AccountReader
	Sessions              store.SessionDayReader   // nil gives the comparison dataDay < buildDay
	CalendarID            string                   // empty means XNYS
	Candidates            store.CandidateReader    // nil gives the gap no_reader
	Earnings              store.EarningsDateReader // nil gives the gap no_reader
	Rule                  compute.OptionNotices    // nil is an error of Build
	Params                compute.NoticeParams
	Sources               map[string]string // alias to margin source: real, estimate or cash; an alias not listed is cash
	Closes                CloseReader       // nil gives the rule no closes
	FX                    bar.FxRateReader  // USDJPY rate for the dollar value beside yen amounts; nil leaves the page as is
	Marks                 mark.Reader       // stored position marks of an estimate alias; nil gives its options no mark price
}

// CloseReader gives the latest closing price on or before day of each symbol it knows; a symbol with no
// price is left out.
type CloseReader interface {
	Closes(ctx context.Context, symbols []string, day contracts.Day) ([]compute.NoticeClose, error)
}

// NewPage is the option_notices_page page for c.
func NewPage(c Config) pages.Page {
	return pages.Page{
		Meta: pages.Meta{Name: "option_notices_page", Schema: "page.option_notices_page.v1"},
		Build: func(ctx context.Context, r store.SeriesReader, day contracts.Day, at time.Time) ([]byte, error) {
			return Build(ctx, c, r, day, at)
		},
	}
}
