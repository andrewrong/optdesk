package option_tracking_page

// Texts of the page. Option terms stay English, other text is Chinese. A gap text is the plain
// sentence of its tracking code; the code word is not shown.
const (
	pageTitle   = pageTitleZh
	flexNote    = flexNoteZh
	markNote    = markNoteZh
	noOpenText  = noOpenZh
	leftOutTail = leftOutTailZh
	staleText   = staleTextZh
	defaultName = "main"

	labelAccount = accountZh + zhLit04
	labelClose   = ""

	dash       = "—"
	notApply   = notApplyZh
	inLife     = inLifeZh
	earlyBadge = earlyZh
	basisHead  = basisZh + zhLit04
	reasonSep  = " · "
	termSep    = " "
	noteSep    = ":"
	idSep      = "-"
	titleSep   = " · "
)

// Tracking codes and the common.v2 reasons they use.
const (
	codeNoMark     = "no_mark"
	codeNoEventRow = "no_event_row"
	codeNoGuardRow = "no_guard_row"
	codeNoFlexRows = "no_flex_rows"
	codeNoAccount  = "no_account"
	codeNoValue    = "no_value"
	codeNoClose    = "no_close"

	codeMarkOnly    = "mark_only"
	codeUnreadable  = "unreadable"
	reasonQuote     = "missing_quote"
	reasonInput     = "missing_input"
	reasonData      = "no_data"
	reasonNoReader  = "no_reader"
	guardUnknownTxt = unconfirmedZh

	badgeClose = zhLit05 // badge of a close from a bar
	badgePrint = zhLit06 // badge of a close from an option_eod print
)

// codeTexts is the sentence of a gap text.
var codeTexts = map[string]string{
	codeNoMark:     noMarkZh,
	codeNoEventRow: noEventRowZh,
	codeNoGuardRow: noGuardRowZh,
	codeNoFlexRows: noFlexRowsZh,
	codeNoAccount:  noAccountZh,
	codeNoValue:    noValueZh,
	codeNoClose:    noCloseZh,
	codeMarkOnly:   markOnlyZh,
	codeUnreadable: unreadableZh,
	"no_reader":    noReaderZh,

	"no_sessions":   noSessionsZh,
	"no_eod_reader": noEodReaderZh,
	"no_candidates": noCandidatesZh,
	"no_names":      noNamesZh,
}

// reasonOf is the common.v2 Gap reason of a tracking code.
var reasonOf = map[string]string{
	codeNoMark:     reasonQuote,
	codeNoEventRow: reasonInput,
	codeNoGuardRow: reasonInput,
	codeNoFlexRows: reasonData,
	codeNoAccount:  reasonData,
	codeNoValue:    reasonData,
	codeNoClose:    reasonQuote,
	codeMarkOnly:   reasonData,
	codeUnreadable: reasonData,
}

// gatherCodes maps a gap name of gather to the tracking code of the page gap.
var gatherCodes = map[string]string{
	gapNoSessions:   "no_sessions",
	gapNoEodReaders: "no_eod_reader",
	gapNoCandidates: "no_candidates",
	gapNoNames:      "no_names",
	gapNoAccount:    codeNoAccount,
}

var badgeMoneyness = map[string]string{"itm": badgeItmZh, "otm": badgeOtmZh, "atm": badgeAtmZh}

const blockedTxt = blockedZh

var badgeGuard = map[string]string{"ok": okZh, "block": blockedTxt, "blocked": blockedTxt, "unknown": guardUnknownTxt, "n/a": notApply}

var guardTone = map[string]string{"ok": "up", "block": "down", "blocked": "down"}

var reasonTexts = map[string]string{
	"early_assignment_risk": earlyAssignZh,
	"no_dividend_info":      noDividendZh,
	"stale_dividend":        staleDividendZh,
}

var checkNotes = map[string]string{
	"not_in_flex":    notInFlexZh,
	"not_in_account": notInAccountZh,
}

// statusTexts is the Chinese word of a closed-position status.
var statusTexts = map[string]string{"open": zhLit07, "closed": zhLit08, "assigned": zhLit09, "expired": zhLit10}

// statusText is the Chinese word of a status; an unknown status is shown as it is.
func statusText(status string) string {
	if text, ok := statusTexts[status]; ok {
		return text
	}
	return status
}
