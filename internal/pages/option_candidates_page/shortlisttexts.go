package option_candidates_page

import "github.com/andrewrong/optdesk/internal/compute/buypriceapi"

// English texts of the short put list (candidates-page-v2.md Decisions 2, 9, 10, 11 and 14). The Chinese hints
// and glosses are in zh_texts.go.
const (
	slRunDayHead   = zhX23
	slScanned      = zhX24
	slPutsSep      = zhX25
	slRows         = zhX26
	slUnderlyings  = zhX27
	slFoldedHead   = zhX28
	slFoldedTail   = zhX29
	slDroppedHead  = zhX30
	slRowOne       = zhX31
	slRowMany      = zhX31
	slBest         = zhX32
	slRange        = "-"
	slPct          = "%"
	slDaysSuffix   = zhX33
	slMarginJoin   = zhX34
	slNoDelta      = zhX35
	slNoYield      = zhX36
	slNoBuyPrice   = zhX37
	slPriceLines   = "/plan/price-lines"
	slWideSpreadID = "wide_spread"
	slWideSpread   = zhX38

	slColStrikeID, slColStrikeLabel         = "strike", zhX8
	slColExpiryID, slColExpiryLabel         = "expiry", zhX7
	slColOTMID, slColOTMLabel               = "otm", zhX39
	slColDeltaID, slColDeltaLabel           = "delta", "Delta"
	slColPremiumID, slColPremiumLabel       = "premium", zhX40
	slColAnnualizedID, slColAnnualizedLabel = "annualized", zhX41
	slColBuyID, slColBuyLabel               = "buy", zhX42
	slColLiquidityID, slColLiquidityLabel   = "liquidity", zhX43

	slChipExpiryID, slChipExpiryLabel = "expiry", zhX7
	slChipStrikeID, slChipStrikeLabel = "strike", zhX44
	slChipDeltaID, slChipDeltaLabel   = "delta", "|Delta|"
	slChipCapID, slChipCapLabel       = "cap", zhX45
	slChipBidID, slChipBidLabel       = "bid", "bid"
	slChipOIID, slChipOILabel         = "open_interest", "OI"
	slChipPresent                     = zhX46

	slDropOverHead = zhX47
	slDropOverTail = zhX48
	slDropOTMLow   = zhX49
	slDropOTMHigh  = zhX50
)

// dropLabels are the labels of the codes of optionshortlist; otm_low, otm_high and over_cap are written with
// the bounds of the result by dropLabel.
var dropLabels = map[string]string{
	"bad_row": zhX51, "no_bid": zhX52, "no_open_interest": zhX53, "no_spot": zhX54,
	"no_delta": slNoDelta, "delta_out": zhX55,
}

// dropHints are the Chinese hints of the codes, by code.
var dropHints = map[string]string{
	"bad_row": zhDropBadRow, "no_bid": zhDropNoBid, "no_open_interest": zhDropNoOpenInterest, "no_spot": zhDropNoSpot,
	"otm_low": zhDropOTMLow, "otm_high": zhDropOTMHigh, "no_delta": zhDropNoDelta, "delta_out": zhDropDeltaOut,
	"over_cap": zhDropOverCap,
}

// buySourceTexts are the label and Chinese gloss of each source code of buySourceCode.
var buySourceTexts = map[string]struct{ label, gloss string }{
	buypriceapi.SourceValuation: {zhX56, zhBuySourceValuation},
	buypriceapi.SourceHand:      {zhX57, zhBuySourceHand},
	buypriceapi.SourceNone:      {tierGreyWord, zhBuySourceNone},
}
