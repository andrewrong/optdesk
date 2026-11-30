package shared

import (
	"context"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// Subject is one company page subject: the issuer, its market, the symbol and the owner's hand price.
type Subject struct {
	Issuer, Market, Symbol, HandPrice string
}

// Spot is the latest quote of a symbol shown on a page: its price text and the day it is of.
type Spot struct {
	Price string
	Day   contracts.Day
}

// BlockFunc returns the JSON of one report block for a day.
type BlockFunc func(ctx context.Context, day contracts.Day, generatedAt time.Time) ([]byte, error)

// RiskBlockFunc returns the JSON of the risks block of a report for a day.
type RiskBlockFunc func(ctx context.Context, day contracts.Day, generatedAt time.Time) ([]byte, error)
