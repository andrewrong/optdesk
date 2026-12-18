// Package option_candidates_page builds the view model of the option candidates page.
//
// Size of short_put_tiers (R-optdesk-23, measured by TestBigByteComposition; see testdata/big_visible.README.md):
// about 62% of its bytes are repeats of label/hint/gloss texts (34, 20 and 12 distinct), 82% sit in the expansion
// fields of fit and check rows, and the only row field the web never reads is company (0.2%).
package option_candidates_page

import (
	"context"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/buypriceapi"
	"github.com/andrewrong/optdesk/internal/compute/optioncandapi"
	"github.com/andrewrong/optdesk/internal/compute/optionevidenceapi"
	"github.com/andrewrong/optdesk/internal/compute/optionfigapi"
	"github.com/andrewrong/optdesk/internal/compute/optionshortlistapi"
	"github.com/andrewrong/optdesk/internal/compute/optiontierapi"
	"github.com/andrewrong/optdesk/internal/compute/settingsapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages"
	"github.com/andrewrong/optdesk/internal/pages/shared"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/bar"
	"github.com/andrewrong/optdesk/internal/store/candidatecur"
	"github.com/andrewrong/optdesk/internal/store/mark"
	"github.com/andrewrong/optdesk/internal/store/openquote"
	"github.com/andrewrong/optdesk/internal/store/ownerset"
	"github.com/andrewrong/optdesk/internal/store/valuation"
)

// ATMFunc returns the implied volatility and the strike of the at-the-money put of one expiry of one
// underlying on a chain day, as decimal text; empty texts with a nil error mean no usable quote.
type ATMFunc func(ctx context.Context, underlyingID int, day, expiry contracts.Day, spot string) (iv, strike string, err error)

// Config is what the option_candidates_page builder needs besides the series reader.
type Config struct {
	RunID, BuildID, Scope string
	Zone                  *time.Location              // generated_at is written in it; nil is an error of Build
	Candidates            store.CandidateReader       // nil gives the gap no_reader
	Figures               optionfigapi.OptionFigures  // the ITM and excess figures of the short-put rows; nil gives the gap no_reader
	Names                 store.InstrumentNameReader  // the ticker source of the display name; nil gives the stored issuer text
	Evidence              optionevidenceapi.Evaluator // nil gives the gap no_reader
	ATMFor                ATMFunc                     // nil gives the gap no_reader
	Readings              store.ReadingViewReader     // nil gives the gap no_reader
	Tiers                 optiontierapi.Tierer        // judges the short-put rows into tiers; nil gives the gap no_reader
	Account               store.AccountReader         // the cash and positions of each alias; nil gives the gap no_reader
	Aliases               []string                    // the account aliases whose cash is read; nil gives the gap no_reader
	Owner                 ownerset.Reader             // the stored rule parameters; nil gives the default 0.3
	RuleParams            settingsapi.RuleParams      // resolves the stored parameters; nil gives the default 0.3
	// FX reads the USDJPY rate of the yen group: it is passed to the tier judge and gives the dollar value written
	// beside each yen amount; nil leaves the yen amounts without a dollar value and the funds of yen rows unknown.
	FX bar.FxRateReader
	// Valuation reads the current valuation of each company; nil gives no valuation block on the strips.
	Valuation valuation.Reader
	// Buy resolves the buy price of a company from its zones; nil gives no valuation block on the strips.
	Buy buypriceapi.Resolver
	// Calendar is the trading calendar that gives the day a market's candidate rows are expected for; nil expects the build day.
	Calendar SessionCalendar
	// CandCur reads the yen candidate rows; nil gives no yen group and the page without one.
	CandCur candidatecur.Reader
	// Shortlist selects the short-put shortlist; nil gives no short_put_list.
	Shortlist optionshortlistapi.Shortlister
	// MarginSources is the margin source of each alias (real, estimate or cash; OT_MARGIN_SOURCES); an alias that
	// is real or estimate is judged by the margin usage after the new put, any other by cash. nil judges every alias by cash.
	MarginSources map[string]string
	// Notices and NoticeParams give the current margin usage of an alias (the same rule as option_notices_page);
	// Closes and Marks are the optional inputs of its estimate. With Notices nil no alias is judged by margin.
	Notices      compute.OptionNotices
	NoticeParams compute.NoticeParams
	Closes       func(ctx context.Context, symbols []string, day contracts.Day) ([]compute.NoticeClose, error)
	Marks        mark.Reader
	// OpenRows reads the stored open rows, NameOpen builds the rule that classifies them and JPNames are the
	// symbols of the JP names of the watch list; with any missing the yen group has no name_outcomes.
	OpenRows openquote.OptionOpenReader
	NameOpen optioncandapi.NewNameOpenRuleFunc
	JPNames  []string
	// CurrentPrice is the one reader of the current price (shared.PriceReader.Current); with it every displayed
	// price and distance from the price comes from the cache and nothing is taken from the stored rows. nil keeps the
	// stored spot of the rows.
	CurrentPrice func(ctx context.Context, symbol string) (shared.CurrentPrice, bool, error)
	// PutDistance are the display thresholds of the short-put rows; the zero value gives 10%, 5% (price within 1.1 x
	// buy price) and 5% for yen.
	PutDistance PutDistanceRules
	// Company is the key of one company to show with all its rows and no distance filter (the "see all" view); empty
	// gives the whole page, an unknown key the whole page with a gap.
	Company string
	// Recapture reads the state of the manual re-capture requests; nil leaves the page without them.
	Recapture func(ctx context.Context) []RecaptureState
	// ScanProgress reads the open scan progress of each market (scanprogress.go); nil leaves the page without bars.
	ScanProgress func(ctx context.Context) []ScanProgressRead
}

// NewPage is the option_candidates_page page for c.
func NewPage(c Config) pages.Page {
	return pages.Page{
		Meta: pages.Meta{Name: "option_candidates_page", Schema: "page.option_candidates_page.v2"},
		Build: func(ctx context.Context, r store.SeriesReader, day contracts.Day, at time.Time) ([]byte, error) {
			return Build(ctx, c, r, day, at)
		},
	}
}
