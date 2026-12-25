package today_page

import "github.com/andrewrong/optdesk/internal/compute/sectortrendapi"

// The rules of the page: every threshold and every rule that picks a name or a word is here; the sentences they
// fill are in zh_texts.go. The thresholds were set by the requirement and may change.

// The thresholds of the environment rows: a row helps or hurts from these on.
const (
	treasuryMove = 0.10 // points of the 10-year yield over five sessions
	spreadMove   = 0.25 // points of the high-yield spread over five sessions
	vixInverted  = 1.0  // VIX over the three-month VIX, above this it hurts
	nearMean     = 2.0  // percent from the 200-day mean that reads as "at the mean"
)

// The thresholds of the company and account blocks.
const (
	bigMove       = 10.0 // percent over five sessions
	reportAhead   = 35   // days before the report of a held company
	maxChanges    = 6
	maxNearest    = 4
	nearZone      = 10.0 // percent of fall that still counts as near the buy zone
	fullBar       = 25.0 // percent of fall that fills a distance bar
	comingDays    = 45
	maxComing     = 6
	topSectors    = 4
	bottomSectors = 5
)

// The effects of an environment row.
const (
	effectHelp = "help"
	effectHurt = "hurt"
	effectFlat = "flat"
)

// The paths the page links to.
const (
	pathMarket    = "/market-state"
	pathCompany   = "/company?c="
	pathCompanies = "/company"
	pathHousehold = "/household"
)

// eventName is the name of a stored kind of event, "" for one the page does not list.
func eventName(kind string) string {
	switch kind {
	case "employment_situation":
		return eventEmployment
	case "cpi":
		return eventCPI
	case "fomc":
		return eventFOMC
	case "boj":
		return eventBOJ
	case "ppi":
		return eventPPI
	case "pce":
		return eventPCE
	case "gdp":
		return eventGDP
	}
	return ""
}

// priorityKind reports whether a kind is listed before the others.
func priorityKind(kind string) bool {
	switch kind {
	case "employment_situation", "cpi", "fomc", "boj":
		return true
	}
	return false
}

// SectorName is the name of a sector fund, "" for another symbol.
func SectorName(symbol string) string {
	switch symbol {
	case "XLK":
		return sectorXLK
	case "XLC":
		return sectorXLC
	case "XLE":
		return sectorXLE
	case "XLF":
		return sectorXLF
	case "XLI":
		return sectorXLI
	case "XLB":
		return sectorXLB
	case "XLP":
		return sectorXLP
	case "XLRE":
		return sectorXLRE
	case "XLU":
		return sectorXLU
	case "XLV":
		return sectorXLV
	case "XLY":
		return sectorXLY
	case "SMH":
		return sectorSMH
	}
	return ""
}

// trendLegend names the strength bands of a cell.
func trendLegend() []legendVM {
	return []legendVM{
		{sectortrendapi.BandStrongMore, bandStrongMoreText}, {sectortrendapi.BandStrong, bandStrongText},
		{sectortrendapi.BandFlat, bandFlatText}, {sectortrendapi.BandWeak, bandWeakText},
		{sectortrendapi.BandWeakMore, bandWeakMoreText},
	}
}
