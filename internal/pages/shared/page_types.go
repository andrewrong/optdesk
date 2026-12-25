package shared

import (
	"context"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// Subject is one company page subject: the issuer, its market, the symbol and the owner's hand price.
// Fund says the stored security type is ETF.
type Subject struct {
	Issuer, Market, Symbol, HandPrice string
	Fund                              bool
}

// Spot is the latest quote of a symbol shown on a page: its price text and the day it is of.
// At and Stale are set by the current price reader: the time of the cached price and whether it is past its age.
type Spot struct {
	Price string
	Day   contracts.Day
	At    time.Time
	Stale bool
}

// BlockFunc returns the JSON of one report block for a day.
type BlockFunc func(ctx context.Context, day contracts.Day, generatedAt time.Time) ([]byte, error)

// RiskBlockFunc returns the JSON of the risks block of a report for a day.
type RiskBlockFunc func(ctx context.Context, day contracts.Day, generatedAt time.Time) ([]byte, error)
