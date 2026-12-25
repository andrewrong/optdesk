// Package closedlegs says which open option legs of the ledger the newer account capture no longer holds.
package closedlegs

import (
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// State is what is known of an open leg of the ledger.
type State string

// The states of a leg.
const (
	StateHeld            State = "held"
	StateSuspectedClosed State = "suspected_closed"
	StateNoCapture       State = "no_capture"
)

const (
	statusOpen  = "open"
	moneyPlaces = 4
)

// Input is the open lots of one account's ledger, the option rows of its newest capture, the trading day of
// that capture (empty: no capture with position rows) and the last day the statement covers (empty: unknown).
type Input struct {
	Positions                []compute.LedgerPosition
	Capture                  []compute.HeldOption
	CaptureDay, StatementDay contracts.Day
}

// Leg is a part of one open lot in one state; Quantity is signed decimal text.
type Leg struct {
	PositionID string
	State      State
	Quantity   string
}

// Result is the state of every open lot, the positions that are still held and the names of the legs
// suspected closed.
type Result struct {
	Legs   []Leg
	Held   []compute.LedgerPosition
	Closed []string
}

// Classify sorts the open lots of in into held and suspected closed. A leg is suspected closed only when the
// capture day is after the statement day; otherwise every lot stays held. Of several lots of one contract the
// newest keep the captured quantity (the broker closes the oldest first). Positions that are not open are
// held as they are.
func Classify(in Input) Result {
	newer := in.CaptureDay != "" && in.StatementDay != "" && in.CaptureDay > in.StatementDay
	left := map[string]decimal.Decimal{}
	for _, h := range in.Capture {
		if q, err := decimal.NewFromString(h.Quantity); err == nil {
			k := contractKey(h.Underlying, h.Right, h.Strike, h.Expiry)
			left[k] = left[k].Add(q)
		}
	}
	kept := make([]decimal.Decimal, len(in.Positions))
	gone := make([]decimal.Decimal, len(in.Positions))
	for i, p := range slices.Backward(in.Positions) {
		q, err := decimal.NewFromString(p.Quantity)
		if p.Status != statusOpen || err != nil || !newer {
			kept[i] = q
			continue
		}
		k := contractKey(p.Underlying, p.Right, p.Strike, p.Expiry)
		if rest := left[k]; rest.Sign() == q.Sign() {
			kept[i] = decimal.Min(rest.Abs(), q.Abs()).Mul(decimal.NewFromInt(int64(q.Sign())))
			left[k] = rest.Sub(kept[i])
		}
		gone[i] = q.Sub(kept[i])
	}
	return resultOf(in, kept, gone)
}

// resultOf writes the legs, the held positions and the closed names from the split quantities.
func resultOf(in Input, kept, gone []decimal.Decimal) Result {
	var out Result
	var order []compute.LedgerPosition
	closed := map[string]decimal.Decimal{}
	for i, p := range in.Positions {
		if p.Status != statusOpen {
			out.Held = append(out.Held, p)
			continue
		}
		if gone[i].IsZero() {
			state := StateHeld
			if in.CaptureDay == "" {
				state = StateNoCapture
			}
			out.Legs = append(out.Legs, Leg{PositionID: p.PositionID, State: state, Quantity: p.Quantity})
			out.Held = append(out.Held, p)
			continue
		}
		if !kept[i].IsZero() {
			out.Legs = append(out.Legs, Leg{PositionID: p.PositionID, State: StateHeld, Quantity: kept[i].String()})
			out.Held = append(out.Held, scaled(p, kept[i]))
		}
		out.Legs = append(out.Legs, Leg{PositionID: p.PositionID, State: StateSuspectedClosed, Quantity: gone[i].String()})
		k := contractKey(p.Underlying, p.Right, p.Strike, p.Expiry)
		if _, seen := closed[k]; !seen {
			order = append(order, p)
		}
		closed[k] = closed[k].Add(gone[i])
	}
	for _, p := range order {
		q := closed[contractKey(p.Underlying, p.Right, p.Strike, p.Expiry)]
		sign := ""
		if q.Sign() > 0 {
			sign = "+"
		}
		out.Closed = append(out.Closed, p.Underlying+" "+p.Right+p.Strike+" "+dayText(p.Expiry)+" ("+sign+q.String()+")")
	}
	return out
}

// scaled is p with the quantity qty, its money figures cut in the same proportion.
func scaled(p compute.LedgerPosition, qty decimal.Decimal) compute.LedgerPosition {
	all, err := decimal.NewFromString(p.Quantity)
	if err != nil || all.IsZero() {
		return p
	}
	cut := func(text string) string {
		v, err := decimal.NewFromString(text)
		if err != nil {
			return text
		}
		return v.Mul(qty).Div(all).RoundBank(moneyPlaces).StringFixed(moneyPlaces)
	}
	p.Quantity = qty.String()
	p.PremiumIncome, p.Commissions, p.UnrealizedPnL = cut(p.PremiumIncome), cut(p.Commissions), cut(p.UnrealizedPnL)
	return p
}

// contractKey identifies a contract whatever the spelling of its strike and expiry.
func contractKey(underlying, right, strike, expiry string) string {
	if v, err := decimal.NewFromString(strike); err == nil {
		strike = v.String()
	}
	return underlying + "|" + strings.ToUpper(right) + "|" + strike + "|" + strings.ReplaceAll(expiry, "-", "")
}

// dayText writes a YYYYMMDD expiry as YYYY-MM-DD; any other text is kept.
func dayText(expiry string) string {
	if d, err := time.Parse("20060102", expiry); err == nil {
		return d.Format(time.DateOnly)
	}
	return expiry
}
