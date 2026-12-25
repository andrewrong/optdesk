// Package option_tracking_page builds the view model of the option tracking page.
package option_tracking_page

import (
	"context"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/trackapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/bar"
	"github.com/andrewrong/optdesk/internal/store/candidaterange"
	"github.com/andrewrong/optdesk/internal/store/mark"
	"github.com/andrewrong/optdesk/internal/store/optionday"
)

// LatestPositions gives the rows of the newest day, at or before cutoff and at most daysBack calendar days before
// it, on which alias has positions; found is false without such a day. The caller of NewPage wires it to
// internal/store/latestpos, which this package may not import.
type LatestPositions func(ctx context.Context, r store.AccountReader, alias string, cutoff time.Time,
	daysBack int) (rows []store.Position, found bool, err error)

// Config is what the option_tracking_page builder needs besides the series reader.
type Config struct {
	RunID, BuildID, Scope string
	Zone                  *time.Location           // nil is an error of Build
	Ledger                store.OptionLedgerReader // nil gives the gap no_reader
	Account               store.AccountReader      // nil gives the gap no_account of the check tables
	Latest                LatestPositions          // required with Account
	Candidates            store.CandidateReader
	Range                 candidaterange.Reader // reads the events of the held underlyings only; nil reads Candidates day by day
	Eod                   store.OptionEodReader
	Catalog               store.OptionEodCatalog
	Names                 store.InstrumentNameReader
	Terms                 store.OptionTermsReader
	Bars                  bar.PriceBarReader // nil gives no bars: the close then comes from the option_eod prints
	Sessions              store.SessionDayReader
	Tracker               trackapi.OptionTracker // nil is an error of Build
	Replay                compute.OptionLedger   // nil is an error of Build
	Marks                 mark.Reader            // nil means no position marks
	Days                  optionday.DayReader    // nil gives every quote coverage cell the gap no_reader
	Params                trackapi.TrackParams
	FX                    bar.FxRateReader // USDJPY rate for the dollar value beside yen amounts; nil leaves the page as is
	CalendarID            string
}

// NewPage is the option_tracking_page page for c.
func NewPage(c Config) pages.Page {
	return pages.Page{
		Meta: pages.Meta{Name: "option_tracking_page", Schema: "page.option_tracking_page.v1"},
		Build: func(ctx context.Context, r store.SeriesReader, day contracts.Day, at time.Time) ([]byte, error) {
			return Build(ctx, c, r, day, at)
		},
	}
}
