// Package bar declares the store of daily price bars and daily FX rates
// (obs.price_bar r1 and obs.fx_rate r1). It holds declarations only; the
// implementation is internal/store/barpg.
package bar

import (
	"context"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// DSNEnvBar names the line that holds the DSN of the role ot_w_bar.
const DSNEnvBar = "OT_PG_DSN_BAR"

// PriceBarWriter inserts price bars. The tables are insert-only: a row that
// exists is never changed, and a restated day is a new row under the next
// AdjustEpoch.
type PriceBarWriter interface {
	// InsertPriceBars writes the rows in one transaction (all rows or none) and
	// returns the number inserted; a key that exists is left as it is and adds
	// none. An empty input makes no database call.
	InsertPriceBars(ctx context.Context, rows []contracts.PriceBar) (inserted int, err error)
}

// BarWriteCount is what one UpsertPriceBars call did to the rows it was given:
// Written rows were inserted or replaced, Unchanged rows were equal to the
// stored one.
type BarWriteCount struct {
	Written, Unchanged int
}

// PriceBarUpserter writes daily bars by the key (InstrumentID, Basis,
// SessionDay): a differing row replaces the stored one, an equal row changes
// nothing, no old value is kept, and the row's AdjustEpoch is ignored. A row
// whose source is not ibkr never replaces a stored row whose source is ibkr and
// counts as unchanged.
// writtenBy names the run (job and day). It is an optional method of the value
// OpenBarFunc returns; the job asserts it at Run.
type PriceBarUpserter interface {
	UpsertPriceBars(ctx context.Context, rows []contracts.PriceBar, writtenBy string) (BarWriteCount, error)
}

// PriceBarReplacer is an optional method of the value OpenBarFunc returns. It writes daily bars by the
// key (InstrumentID, Basis, SessionDay): a stored row of the same key is replaced whatever its source
// (unlike PriceBarUpserter, no source wins), and no row is deleted. writtenBy names the run (job and day).
type PriceBarReplacer interface {
	ReplacePriceBars(ctx context.Context, rows []contracts.PriceBar, writtenBy string) (BarWriteCount, error)
}

// PriceBarReader reads price bars.
type PriceBarReader interface {
	// PriceBars returns the winner rows of one instrument and basis ("trades" or
	// "adjusted_last") with session day between from and to, both ends inclusive:
	// for each day the row of the highest AdjustEpoch of the pair, ascending by
	// day. Rows carry AdjustEpoch. No rows gives an empty slice.
	PriceBars(ctx context.Context, instrumentID int64, basis string, from, to contracts.Day) ([]contracts.PriceBar, error)
}

// FxRateWriter inserts daily FX rates, insert-only like PriceBarWriter.
type FxRateWriter interface {
	// InsertFxRates writes the rows in one transaction and returns the number
	// inserted; a key that exists is left as it is and adds none.
	InsertFxRates(ctx context.Context, rows []contracts.FxRate) (inserted int, err error)
}

// FxWriteCount is what one UpsertFxRates call did to the rows it was given:
// Written rows were inserted or replaced, Unchanged rows were equal to the
// stored one.
type FxWriteCount struct {
	Written, Unchanged int
}

// FxRateUpserter writes daily FX rates by the key (pair, RateDay): a differing
// row replaces the stored one, an equal row changes nothing, and no old value
// is kept. writtenBy names the run (job and day). It is an optional method of
// the value OpenBarFunc returns; the job asserts it at Run.
type FxRateUpserter interface {
	UpsertFxRates(ctx context.Context, rows []contracts.FxRate, writtenBy string) (FxWriteCount, error)
}

// FxRateIntradayUpserter writes the intraday mid of a pair for the day of the quote: the row of the day is
// inserted, or replaced by the newest mid and its quote instant while the row's last writer was an intraday run.
// A row written by the end-of-day job (or any other writer) is final and is left alone (counted Unchanged).
// writtenBy must start with "fx_intraday:". It is an optional method of the value OpenBarFunc returns.
type FxRateIntradayUpserter interface {
	UpsertFxRatesIntraday(ctx context.Context, rows []contracts.FxRate, writtenBy string) (FxWriteCount, error)
}

// FxRateReader reads daily FX rates.
type FxRateReader interface {
	// FxRates returns the rates of pair (six capitals, for example JPY rate) with
	// rate day between from and to, both ends inclusive, ascending by day.
	FxRates(ctx context.Context, pair string, from, to contracts.Day) ([]contracts.FxRate, error)
	// LatestFxRate returns the rate of the newest rate day on or before asOf.
	// There is no fallback: when no such row exists the answer is the zero rate
	// with found false and no error, never a default or a later day.
	LatestFxRate(ctx context.Context, pair string, asOf contracts.Day) (rate contracts.FxRate, found bool, err error)
}

// BarStore is the writers and the readers of both datasets, with Close.
type BarStore interface {
	PriceBarWriter
	PriceBarReader
	FxRateWriter
	FxRateReader
	Close() error
}

// OpenBarFunc opens the bar store (internal/store/barpg.Open, wrapped by cmd/ot)
// with the DSN of the line DSNEnvBar.
type OpenBarFunc func(ctx context.Context, dsn string) (BarStore, error)
