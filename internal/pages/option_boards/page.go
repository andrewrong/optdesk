// Package option_boards builds the one-stock option page (board 18) from stored candidate rows.
package option_boards

import (
	"context"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages"
	"github.com/andrewrong/optdesk/internal/pages/shared"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/bar"
	"github.com/andrewrong/optdesk/internal/store/openquote"
)

// RefreshState is the state of the refresh button, filled by the route and copied into the refresh object of the page.
// The builders read no clock, no flag and no calendar. Reason says in words why Enabled is false.
type RefreshState struct {
	Enabled bool
	Reason  string
	Symbols []string
	Notice  string
	Fresh   int
	Total   int
}

// StockConfig is what BuildStock reads. Key is the ticker or a stored issuer text of the company shown; Names is the ticker source.
// A nil Zone is an error of BuildStock.
type StockConfig struct {
	RunID, BuildID, Scope string
	Zone                  *time.Location
	Candidates            store.CandidateReader
	Eod                   store.OptionEodReader
	Names                 store.InstrumentNameReader
	Quotes                openquote.OptionOpenReader
	Refresh               RefreshState
	Key                   string
	// Tiers is the judgement of the candidates page of the short puts of a data day, by instrument id; nil, or a
	// contract it does not name, gives no judgement and so no advice.
	Tiers func(ctx context.Context, day contracts.Day) (map[int]ContractTier, error)
	// Currency is the currency of the rows shown: "JPY" writes the amounts in yen; empty keeps the plain numbers.
	Currency string
	// FX reads the USDJPY rate of a yen page: the dollar value is written beside each yen amount; nil leaves the page as is.
	FX       bar.FxRateReader
	Readings store.ReadingViewReader // nil: every row of the volatility view is a gap
	// CurrentPrice is the one reader of the current price (shared.PriceReader.Current); nil shows no price.
	CurrentPrice func(ctx context.Context, symbol string) (shared.CurrentPrice, bool, error)
	// LiveSpot is the price the refresh of today pulled for symbol (in memory); nil or false keeps the cached price.
	LiveSpot func(symbol string) (LiveSpot, bool)
}

// The tiers of a judged contract, as the candidates page names them.
const (
	TierFits  = "fits"
	TierCheck = "check"
	TierGrey  = "grey"
)

// ContractTier is what the candidates page says of one contract: its tier, the words of its reasons, and its
// annualised yield as that page writes it ("12.3%"; empty when it has none).
type ContractTier struct {
	Tier    string
	Reasons []string
	Yield   string
}

// LiveSpot is a price pulled by the live refresh and the time it was pulled.
type LiveSpot struct {
	Price string
	At    time.Time
}

// NewStockPage is the stock_option_page page for c; its Build ignores the series reader and reads those of c.
func NewStockPage(c StockConfig) pages.Page {
	return pages.Page{
		Meta: pages.Meta{Name: "stock_option_page", Schema: "page.stock_option_page.v3"},
		Build: func(ctx context.Context, r store.SeriesReader, day contracts.Day, generatedAt time.Time) ([]byte, error) {
			return BuildStock(ctx, c, r, day, generatedAt)
		},
	}
}
