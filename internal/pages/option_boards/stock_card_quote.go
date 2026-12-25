package option_boards

import (
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/shared"
)

// quoteWhen is the time and source of the quote behind the bid and ask of a card: the open snapshot or refresh
// with its received time (and New York time), or the close day of an archive quote.
func quoteWhen(r stockRow) string {
	q := r.Quote
	if q.Source == sourceArchive || q.at.IsZero() {
		return fmt.Sprintf(zhQClose, shortDay(q.eodDay))
	}
	return openWhen(q, r.Zone, r.Tokyo)
}

// openWhen is the source and received time of an open or refresh quote in zone, with the same instant at the
// exchange: Tokyo for a JP stock, else New York. Without that zone's data the second time is left out.
func openWhen(q quote, zone *time.Location, tokyo bool) string {
	local := q.at.In(zone).Format("15:04")
	name, snap, refresh := "America/New_York", zhQSnapshot, zhQRefresh
	if tokyo {
		name, snap, refresh = "Asia/Tokyo", zhQSnapTokyo, zhQRefreshTokyo
	}
	exchange, err := time.LoadLocation(name)
	switch {
	case err != nil && q.Source == sourceRefresh:
		return fmt.Sprintf(zhQRefreshNo, local)
	case err != nil:
		return fmt.Sprintf(zhQSnapNoNY, local)
	case q.Source == sourceRefresh:
		snap = refresh
	}
	return fmt.Sprintf(snap, local, q.at.In(exchange).Format("15:04"))
}

// shortDay is "MM-DD" of a "YYYY-MM-DD" text; any other text is shown as it is.
func shortDay(day string) string {
	if t, err := time.Parse(time.DateOnly, day); err == nil {
		return t.Format("01-02")
	}
	return day
}

// midText is (bid+ask)/2 written exactly, or the gap word when either side is not a plain decimal.
func midText(bid, ask string) string {
	if !hasBid(bid) || !hasBid(ask) {
		return gapText
	}
	b, ok1 := new(big.Rat).SetString(bid)
	a, ok2 := new(big.Rat).SetString(ask)
	if !ok1 || !ok2 || decimalPattern.FindString(bid) == "" || decimalPattern.FindString(ask) == "" {
		return gapText
	}
	sum := new(big.Rat).Add(a, b)
	sum.Quo(sum, big.NewRat(2, 1))
	out := sum.FloatString(12)
	out = strings.TrimRight(strings.TrimRight(out, "0"), ".")
	return out
}

// adviceOf is the advice line of a card: no sale of an in-the-money put or of a blocked row, else what the tier of
// the candidates page says; only a fits contract gets the sale advice, which names the source of its quote.
func adviceOf(r stockRow) string {
	if r.ATM {
		return zhATMAdvice
	}
	if r.ITM {
		return zhITMAdvice
	}
	if !r.ok() {
		return fmt.Sprintf(zhQBlocked, blockReason(r))
	}
	switch {
	case r.Tier == nil:
		return zhNoTier
	case r.Tier.Tier == TierCheck:
		return fmt.Sprintf(zhCheckAdvice, strings.Join(r.Tier.Reasons, zhReasonJoin))
	case r.Tier.Tier != TierFits:
		return fmt.Sprintf(zhNoSale, strings.Join(r.Tier.Reasons, zhReasonJoin))
	}
	src := zhQCloseWord
	if r.Live != nil {
		src = zhQSnapWord
		if r.Quote.Source == sourceRefresh {
			src = zhQRefrWord
		}
	}
	return fmt.Sprintf(zhX22, src)
}

// blockReason is the Chinese text of the first blocking gate of a row.
func blockReason(r stockRow) string {
	for _, g := range r.Gates {
		if g.Status != "block" {
			continue
		}
		if t := reasonText(g.Reason); t != "" {
			return t
		}
		return fmt.Sprintf(zhQGateWhy, g.Reason)
	}
	return zhQGate
}

// liquidityOf is the liquidity line: the volume of the snapshot day or of the close day, and the open interest of the
// close day, each with its date.
func liquidityOf(r stockRow, day contracts.Day) string {
	eod := shortDay(r.Quote.eodDay)
	if r.Live != nil {
		return fmt.Sprintf(zhQVolume, r.Live.Volume, fmt.Sprintf(zhQSnapDay, shortDay(string(day))), r.Eod.OpenInterest, fmt.Sprintf(zhQClose, eod))
	}
	return fmt.Sprintf(zhQVolume, r.Eod.Volume, fmt.Sprintf(zhQClose, eod), r.Eod.OpenInterest, fmt.Sprintf(zhQClose, eod))
}

// reasonText is the Chinese text of a stored gate reason, or empty for a reason it does not know.
func reasonText(reason string) string {
	switch reason {
	case "stale_quote", "delayed_data", "stale_chain":
		return zhQRStale
	case "no_live_quote":
		return zhQRNoLiveQuote
	case "no_live_spot":
		return zhQRNoLiveSpot
	case "refresh_failed":
		return zhQRRefreshFail
	case "no_open_interest":
		return zhQRNoOI
	case "low_open_interest":
		return zhQRLowOI
	case "no_quote", "no_bid", "no_ask", "small_bid_size":
		return zhQROneSided
	case "wide_spread":
		return zhQRWide
	case "earnings_before_expiry":
		return zhQREarnings
	case "cash_short":
		return zhQRCashShort
	case "margin_high":
		return zhQRMarginHigh
	case "margin_short":
		return zhQRMarginShrt
	case "delta_above_bound":
		return zhQRDelta
	case "delta_unknown":
		return zhQRDeltaUnk
	case "no_jpy_funds":
		return zhQRNoJPY
	}
	return ""
}

// snapshotOfSpot is the open snapshot quote a price comes from: a "live" price that is the underlying price of an
// open-pull row was not pulled now, it is that snapshot's, so it takes the snapshot's time. Nil when the price is live.
func snapshotOfSpot(rows []stockRow, spot *shared.CurrentPrice, live bool) *quote {
	if spot == nil || !live {
		return nil
	}
	for _, r := range rows {
		if r.Live != nil && r.Quote.Source == sourceOpenPull && r.Live.Under == spot.Price {
			q := r.Quote
			return &q
		}
	}
	return nil
}
