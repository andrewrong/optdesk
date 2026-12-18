package optioncand

import (
	"math/big"
	"sort"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
)

const (
	maxAccountAge = 1
	daysPerYear   = 365
)

// buyPriceGate never blocks: the buy price is a hint (owner 2026-11-26). A missing buy price is marked
// no_buy_price and a break-even above it above_buy_price, both by evaluatePut.
func buyPriceGate() compute.GateResult {
	return gate("buy_price", compute.GatePass, "")
}

// aboveBuyPrice: strike minus bid (a missing bid counts as no premium) is above a usable buy price.
func aboveBuyPrice(in compute.CandidateInput, strike, premium *big.Rat) bool {
	buy, ok := parseDec(in.BuyPrice)
	return ok && new(big.Rat).Sub(strike, premium).Cmp(buy) > 0
}

// quoteGate: the first blocking reason wins; delayed data is unknown only when nothing blocks.
func quoteGate(q compute.OptionQuote, p compute.CandidateParams, runAt time.Time, bid, ask *big.Rat, hasBid, hasAsk bool, sp sanityIn) compute.GateResult {
	block := func(reason string) compute.GateResult { return gate("quote", compute.GateBlock, reason) }
	switch {
	case !q.QuoteOK:
		return block("no_quote")
	case !hasBid || bid.Sign() <= 0:
		return block("no_bid")
	case !hasAsk:
		return block("no_ask")
	case !sane(bid, ask, p, sp):
		return block("bad_quote")
	case q.BidSize < p.MinBidSize:
		return block("small_bid_size")
	}
	if spreadTier(bid, ask, p) == spreadBlock {
		return block("wide_spread")
	}
	// a negative open interest was not captured; a captured 0 is a number like any other
	if q.OpenInterest < 0 && !p.AllowMissingOpenInterest {
		return block("no_open_interest")
	}
	if q.OpenInterest >= 0 && q.OpenInterest < p.MinOpenInterest {
		return block("low_open_interest")
	}
	if stale(q, p, runAt) {
		return block("stale_quote")
	}
	switch q.MarketDataType {
	case 1:
	case 2:
		return block("frozen_quote")
	default:
		return gate("quote", compute.GateUnknown, "delayed_data")
	}
	return gate("quote", compute.GatePass, "")
}

type spreadClass int

const (
	spreadPass  spreadClass = iota // within max_spread x mid, or within spread_abs_ok dollars
	spreadLimit                    // above max_spread x mid, within wide_spread_max x mid: pass, price with a limit order
	spreadBlock                    // wider than every tier
)

// spreadTier sorts the quote by its spread. An empty WideSpreadMax turns the limit tier off.
func spreadTier(bid, ask *big.Rat, p compute.CandidateParams) spreadClass {
	maxSpread, _ := parseDec(p.MaxSpread)
	if maxSpread == nil {
		maxSpread = new(big.Rat)
	}
	spread := new(big.Rat).Sub(ask, bid)
	mid := midOf(bid, ask, true, true)
	if abs, ok := parseDec(p.SpreadAbsOk); ok && spread.Cmp(abs) <= 0 {
		return spreadPass
	}
	if spread.Cmp(new(big.Rat).Mul(maxSpread, mid)) <= 0 {
		return spreadPass
	}
	if wide, ok := parseDec(p.WideSpreadMax); ok && spread.Cmp(new(big.Rat).Mul(wide, mid)) <= 0 {
		return spreadLimit
	}
	return spreadBlock
}

// limitGuidance are the marks of the order guidance of a row of the limit tier, for the page to print: the spread
// as a percent of mid, the annualized yield at the bid and at the mid (percent) and the lowest limit price,
// bid + a quarter of the spread.
func limitGuidance(bid, ask, strike *big.Rat, dte int) []string {
	if dte <= 0 || strike.Sign() <= 0 {
		return nil
	}
	hundred := big.NewRat(100, 1)
	spread := new(big.Rat).Sub(ask, bid)
	mid := midOf(bid, ask, true, true)
	pct := func(r *big.Rat) string { return formatFixed(new(big.Rat).Mul(r, hundred), 1) }
	floor := new(big.Rat).Add(bid, new(big.Rat).Quo(spread, big.NewRat(4, 1)))
	return []string{
		"wide_spread_pct:" + pct(new(big.Rat).Quo(spread, mid)),
		"wide_ann_bid:" + pct(annualized(bid, strike, dte)),
		"wide_ann_mid:" + pct(annualized(mid, strike, dte)),
		"wide_limit_price:" + formatFixed(floor, 2),
	}
}

// sanityIn is what the sanity check of a quote needs besides the quote: for a put, its strike and the spot.
type sanityIn struct {
	put          bool
	strike, spot *big.Rat
	spotOK       bool
}

const defaultSanityTolerance = "0.01"

// sane is whether the quote is possible: bid <= ask, mid > 0 and, for a put with a known spot, mid not below
// max(0, strike - spot) by more than SanityTolerancePct of the strike.
func sane(bid, ask *big.Rat, p compute.CandidateParams, sp sanityIn) bool {
	if bid.Cmp(ask) > 0 {
		return false
	}
	mid := midOf(bid, ask, true, true)
	if mid.Sign() <= 0 {
		return false
	}
	if !sp.put || !sp.spotOK {
		return true
	}
	tol, ok := parseDec(p.SanityTolerancePct)
	if !ok {
		tol, _ = parseDec(defaultSanityTolerance)
	}
	floor := new(big.Rat).Sub(sp.strike, sp.spot)
	if floor.Sign() < 0 {
		floor = new(big.Rat)
	}
	floor.Sub(floor, new(big.Rat).Mul(tol, sp.strike))
	return mid.Cmp(floor) >= 0
}

// stale is whether an open quote is too old at the run: it belongs to an older capture than the latest, or the
// capture it belongs to finished more than MaxQuoteAgeMinutes before the run (received_at of a batch does not count,
// a capture takes minutes to arrive). Without a capture end the received_at stands in. An eod row carries neither,
// and a zero run time or limit turns the check off.
func stale(q compute.OptionQuote, p compute.CandidateParams, runAt time.Time) bool {
	if p.MaxQuoteAgeMinutes <= 0 || runAt.IsZero() {
		return false
	}
	at := q.CaptureEndAt
	if at.IsZero() {
		at = q.ReceivedAt
	}
	if at.IsZero() {
		return false
	}
	if q.NotLatestCapture {
		return true
	}
	return runAt.Sub(at) > time.Duration(p.MaxQuoteAgeMinutes)*time.Minute
}

// fundingGate checks strike x multiplier against each alias's available funds.
func fundingGate(in compute.CandidateInput, strike *big.Rat, multiplier, cashCurrency string) (compute.GateResult, map[string]string) {
	accounts := append([]compute.AliasFunds(nil), in.Accounts...)
	sort.SliceStable(accounts, func(i, j int) bool { return accounts[i].Alias < accounts[j].Alias })
	if len(accounts) == 0 {
		return gate("funding", compute.GatePass, ""), nil
	}
	mult, multOK := parseDec(multiplier)
	fits := map[string]string{}
	reason, anyFit := "", false
	for _, a := range accounts {
		verdict, why := "unknown", ""
		funds, fundsOK := parseDec(a.Funds)
		age, ageOK := sessionAge(in.SessionDays, a.CaptureDay, in.RunDay)
		switch {
		case !ageOK || age > maxAccountAge:
			why = "stale_account"
		case a.Currency != cashCurrency:
			why = "no_fx"
		case !fundsOK || !multOK:
			why = "no_account"
		case new(big.Rat).Mul(strike, mult).Cmp(funds) <= 0:
			verdict, anyFit = "fit", true
		default:
			verdict = "no_fit"
		}
		fits[a.Alias] = verdict
		if verdict == "unknown" && reason == "" {
			reason = why
		}
	}
	switch {
	case anyFit:
		return gate("funding", compute.GatePass, ""), fits
	case reason != "":
		return gate("funding", compute.GateUnknown, reason), fits
	}
	return gate("funding", compute.GateBlock, "no_fit"), fits
}

// cashRateGate: the annualized yield must be above DGS3MO (percent) of a fresh day.
func cashRateGate(in compute.CandidateInput, p compute.CandidateParams, yield *big.Rat) compute.GateResult {
	rate, ok := parseDec(in.Rate)
	if !ok {
		return gate("cash_rate", compute.GateUnknown, "no_rate")
	}
	age, dok := dayDiff(in.RateDay, in.RunDay)
	if !dok || age < 0 || age > p.MaxRateAgeDays {
		return gate("cash_rate", compute.GateUnknown, "stale_rate")
	}
	rate.Quo(rate, big.NewRat(100, 1))
	if yield.Cmp(rate) <= 0 {
		return gate("cash_rate", compute.GateBlock, "yield_below_cash")
	}
	return gate("cash_rate", compute.GatePass, "")
}

// midOf is (bid + ask) / 2, the premium of the yield; 0 when the bid or the ask is missing.
func midOf(bid, ask *big.Rat, hasBid, hasAsk bool) *big.Rat {
	if !hasBid || !hasAsk {
		return new(big.Rat)
	}
	mid := new(big.Rat).Add(bid, ask)
	return mid.Quo(mid, big.NewRat(2, 1))
}

// annualized is (premium / strike) x (365 / dte), with the premium the mid of the quote.
func annualized(bid, strike *big.Rat, dte int) *big.Rat {
	y := new(big.Rat).Quo(bid, strike)
	return y.Mul(y, big.NewRat(daysPerYear, int64(dte)))
}
