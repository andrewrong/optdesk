package compute

import "github.com/andrewrong/optdesk/internal/contracts"

// NoticePosition is one held position as plain text, for the option notices. MarkPrice is the stored
// mark of the position per unit as decimal text (the option price of an option); empty when none is known.
type NoticePosition struct {
	Symbol, SecType, Expiry, Strike, Right, Multiplier, Quantity, Currency string
	MarkPrice                                                              string
}

// NoticeGuard is a stored held-call guard verdict; Reasons are the codes of its blocked gates.
type NoticeGuard struct {
	Symbol, Expiry, Strike, Status string
	Reasons                        []string
}

// NoticeEarnings is the next earnings day of an issuer; Next is nil when none is known.
type NoticeEarnings struct {
	Symbol string
	Next   *contracts.Day
}

// NoticeValue is one stored account value as decimal text, such as the cushion tag.
type NoticeValue struct {
	Tag, Value, Currency string
}

// NoticeClose is the latest close of one underlying as decimal text.
type NoticeClose struct {
	Symbol, Price string
}

// MarginUsage is maintenance margin over net liquidation now and after the short puts near expiry are
// exercised, as ratio text with four decimals. Source is "real" or "estimate"; Partial is true when
// Missing symbols had no close and were left out.
type MarginUsage struct {
	Source, Current, Projected string
	Partial                    bool
	Missing                    []string
}
