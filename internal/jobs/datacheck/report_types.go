package datacheck

import (
	"context"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// ReportRecord is what is kept of the daily report of one market and day: when it was built, whether it was
// delivered and, when not, why (a class word, never a message text).
type ReportRecord struct {
	Market  string
	Day     contracts.Day
	BuiltAt time.Time
	Sent    bool
	Reason  string
}

// ReportLog keeps the state of the daily reports. cmd/ot implements it; Put replaces the record of (Market, Day).
type ReportLog interface {
	Get(ctx context.Context, market string, day contracts.Day) (ReportRecord, bool, error)
	Put(ctx context.Context, r ReportRecord) error
}

// BatchQuality is one capture batch of a dataset: its rows and the rows that are not of the expected market data
// type or whose quote time is before the session open.
type BatchQuality struct {
	Batch       string
	Rows, Stale int
}

// DatasetQuality is what the stored rows of one quote dataset (option_open or quote_snapshot) of one market and
// day say: rows, rows without bid or ask, rows without a stock price, the instruments and those whose quotes are
// identical across the day's slots, the capture batches, and the rows received outside the slot window or on a
// later local day.
type DatasetQuality struct {
	Dataset                           string
	Rows, BidAskMissing, PriceMissing int
	Instruments, IdenticalInstruments int
	Batches                           []BatchQuality
	LateRows                          int
	// OldRows are the rows whose event_ts is more than the manifest's old_quote_minutes before received_at.
	OldRows int
}

// QualityQuery asks for the quality of the quote datasets of one market and day.
type QualityQuery struct {
	Day      contracts.Day
	Currency string
	// ExpectedDataType is the market_data_type the market's batches should carry.
	ExpectedDataType int
	// OldQuoteMinutes is how long before received_at an event_ts makes a row an old quote.
	OldQuoteMinutes int
}

// QualityReader reads the quote quality from stored data; it never asks the broker.
type QualityReader interface {
	Quality(ctx context.Context, q QualityQuery) ([]DatasetQuality, error)
}

// ReportStores makes the instance of a market send the daily report. Label is the market's name in the text.
type ReportStores struct {
	Log              ReportLog
	Quality          QualityReader
	Label            string
	Currency         string
	ExpectedDataType int
}
