package option_boards

// Texts of the shell of both pages. Option terms stay English, other text is Chinese (option-pages-v22
// Decision 6).
const (
	optionTitle      = zhX46
	stockTitle       = zhX47
	candidatesSource = "candidates"

	jpNote         = zhX48
	gapNoReader    = zhX49
	gapNoRows      = zhX50
	staleDayPrefix = zhX51
	staleDaySuffix = zhX52
	gapStale       = zhX53

	noCardText = zhX15
	footerText = zhX54
	policyText = zhX55
	trendText  = zhX56
)

// Texts of the volatility view of the stock page (docs/design/vol-edge.md, Interface item 4).
const (
	volMethodText = zhX57 +
		zhX58 +
		zhX59 +
		zhX60

	volTail = zhX61 +
		zhX62

	volAbove    = zhX63 + volTail
	volBelow    = zhX64 + volTail
	volInside   = zhX65 + volTail
	volNoEdge   = zhX66 + volTail
	volDeadBand = "0.010000"
)
