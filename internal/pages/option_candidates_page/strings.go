package option_candidates_page

// Texts of the page. Option terms stay English, other text is Chinese (option-pages-v22 Decision 6).
const (
	pageTitle    = zhPageTitle
	estimateNote = zhEstimateNote
	jpNote       = zhJPNote
	bidLabel     = zhX58
	bidHint      = zhX59
	itmHint      = zhX60
	wordAbove    = zhX61
	wordBelow    = zhX62
	staleBadge   = zhX63
	dash         = "—"
	unreadable   = zhX64
	passText     = zhX1

	gapNoReader       = zhX65
	gapUnknownCompany = zhX66
	gapNoRun          = zhX67
	gapNoRows         = zhX68
	fitSeparator      = " "
	listSeparator     = ";"

	markEodFallback = "eod_fallback"

	markSpotQuotePrefix = "spot_quote:"
	markSpotChain       = "spot_chain"
	markChainDayPrefix  = "chain_day:"

	countsLineOpen  = zhCountsLineOpen
	countsLineClose = zhCountsLineClose
	countsLineTail  = zhCountsLineTail
	countsGloss     = zhX69
)

// groupTitleOf is the title of a group: the two short-put groups differ by currency.
func groupTitleOf(s groupSpec) string {
	if s.kind == kindShortPut && s.currency == currencyJPY {
		return zhGroupPutJP
	}
	return groupTitles[s.kind]
}

var groupTitles = map[string]string{
	kindShortPut:      zhGroupPut,
	kindCoveredCall:   zhGroupCall,
	kindHeldCallGuard: zhGroupGuard,
}

// markHints are the short Chinese hints of the marks; a mark not listed is shown as it is stored.
var markHints = map[string]string{
	"itm":                     zhX70,
	"earnings_unconfirmed":    zhX71,
	"earnings_beyond_horizon": zhX72,
	"no_dividend":             zhX73,
	"eod_fallback":            zhX74,
	"oi_prior_session":        zhX75,
	"no_jpy_rate":             markHintNoJPYRateZh,
	"no_jpy_funds":            markHintNoJPYFundsZh,
	"strong_buy":              zhX76, //
	"above_buy_price":         zhX77, // the dot is part of the hint: fitSeparator joins it
}

// fitHints are the hints of the stored fit words.
var fitHints = map[string]string{
	"fit":     zhX78,
	"no_fit":  zhX79,
	"unknown": zhX80,
}

// reasonTexts holds the sentence of each known code: the codes of option-candidates.md Decisions 7, 11 and 12.
var reasonTexts = map[string]string{
	"no_buy_price":           zhX81,
	"earnings_before_expiry": zhX82,
	"yield_below_cash":       zhX83,
	"stale_chain":            zhX84,
	"no_fx":                  zhX85,
	"no_free_shares":         zhX86,
	"strike_floor":           zhX87,
	"early_assignment_risk":  zhX88,
	"no_quote":               zhX89,
	"no_bid":                 zhX52,
	"no_ask":                 zhX90,
	"small_bid_size":         zhX91,
	"wide_spread":            zhX92,
	"low_open_interest":      zhX93,
	"delayed_data":           zhX94,
	"above_buy_price":        zhX95,
	"earnings_unsupported":   zhX96,
	"earnings_error":         zhX97,
	"no_earnings":            zhX98,
	"stale_earnings":         zhX99,
	"beyond_horizon":         zhX100,
	"no_fit":                 zhX101,
	"stale_account":          zhX102,
	"no_account":             zhX103,
	"no_rate":                zhX104,
	"stale_rate":             zhX105,
	"below_floor":            zhX87,
	"no_floor":               zhX106,
	"no_dividend_info":       zhX107,
	"stale_dividend":         zhX108,
}

// Texts of the evidence columns (candidates-evidence.md Decisions 6, 9, 10, 14 and 15).
const (
	evBelowBuyLabel   = zhX109
	evOneSigmaLabel   = zhX110
	evBidFcstLabel    = zhX111
	evSkewLabel       = zhX112
	evForecastLabel   = zhX113
	evIVPLabel        = "IVP"
	evVolEdgeLabel    = zhX114
	evLabelsLabel     = zhX115
	evDayHead         = zhX116
	evBadgeDay        = zhX117
	evBelowBuyHint    = zhX118
	evOneSigmaHint    = zhX119
	evSkewHint        = zhX120
	evLabelsHint      = zhX121
	evForecastHint    = zhX122
	evIVPHint         = zhX123
	evVolEdgeHint     = zhX124
	evBidFcstHintHead = zhX125
	trialRateSentence = zhX126
	evBidFcstDays     = zhX127
	evBidFcstRate     = zhX128
	evNoRateDay       = zhX129
	trialRateNote     = zhTrialNote

	evPerShare    = zhX130
	evPerContract = zhX131
	evModelPrice  = zhX132
	evSigmaBadge  = zhX133
	evATMBadge    = zhX134
	evATMAt       = zhX135
	evLastError   = zhX136
	evAsOf        = zhX137
	evPts         = zhX138
	evDeltaNone   = zhX139

	gapNoSpot      = zhX54
	gapNotStored   = zhX140
	gapNoATM       = zhX141
	gapNoBuy       = zhX81
	gapNoForecast  = zhX142
	gapNoRate      = zhX143
	gapNoFair      = zhX144
	gapNoReadings  = zhX145
	gapNoTicker    = zhX146
	readNoReader   = "no_reader"
	readNoInput    = "no_input"
	forecastBrOpen = " ("
)

// labelTexts are the badge words of Evidence.Labels (Decision 14); a label not listed is shown as it is.
var labelTexts = map[string]string{
	"no_edge_at_bid":     zhX147,
	"delta_outside_band": zhX148,
	"ex_div_inside_life": zhX149,
}

// readingReasons are the stored reason codes of a missing reading, as the single-name page names them.
var readingReasons = map[int]string{1: "no_input", 2: "short_history", 3: "stale_input", 4: "zero_range", 5: "bad_input"}
