package option_boards

import "time"

// The stored issuer texts of the watch list; the display names are the tickers of nameFake.
const (
	issuerApple = "cik:0000320193"
	issuerMsft  = "cik:0000789019"
)

// buildAt is 09:30 on the build day in the owner zone, given in UTC.
var buildAt = time.Date(2026, 11, 10, 1, 30, 0, 0, time.UTC)
