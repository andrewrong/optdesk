package option_pnl_page

// Texts of the page. Design: docs/design/options-pnl-page.md#Decisions.
const (
	pageTitle = zhLit54

	modelNote    = modelNoteZh
	quoteDayNote = quoteDayNoteZh
	callsTail    = callsTailZh
	longsTail    = longsTailZh

	sampleFew  = sampleFewZh
	sampleEnuf = sampleEnufZh

	defaultName = "main"

	// gap codes of the page (Decision 17).
	codeNoReader     = "no_reader"
	codeNoFlexRows   = "no_flex_rows"
	codeNoSessions   = "no_sessions"
	codeNoQuoteReder = "no_quote_reader"

	reasonNoReader = "no_reader"
	reasonData     = "no_data"
	reasonQuote    = "missing_quote"
	reasonInput    = "missing_input"

	notStored  = zhLit55
	minusSign  = "−"
	statusOpen = "open"
)

var codeTexts = map[string]string{
	codeNoReader:     gapNoReaderZh,
	codeNoFlexRows:   gapNoFlexRowsZh,
	codeNoSessions:   gapNoSessionsZh,
	codeNoQuoteReder: gapNoQuoteReaderZh,
}

var codeReasons = map[string]string{
	codeNoReader:     reasonNoReader,
	codeNoFlexRows:   reasonData,
	codeNoSessions:   reasonNoReader,
	codeNoQuoteReder: reasonNoReader,
}

// classes of a lot the page cannot split (Decision 7).
const (
	classNoMark    = "no_mark"
	classNoClose   = "no_close"
	classNoLedger  = "no_ledger"
	classRefused   = "refused"
	refusedPrefix  = zhLit56
	noQuotesBadge  = zhLit57
	ledgerMissing  = zhLit55
	markedAtMid    = zhLit58
	circularNote   = circularNoteZh
	leftOutHead    = leftOutHeadZh
	noBookLine     = noBookLineZh
	brokerDiffers  = brokerDiffersZh
	brokerSame     = "same"
	badgeTwoDay    = zhLit59
	badgeWide      = zhLit60
	badgeLate      = zhLit61
	badgeRoll      = zhLit62
	badgeUnsplit   = zhLit63
	noQuoteDays    = noQuoteDaysZh
	notComputed    = notComputedZh
	assignmentText = cardHintAssignmentZh
)

var classTexts = map[string]string{
	classNoMark:   classNoMarkZh,
	classNoClose:  classNoCloseZh,
	classNoLedger: classNoLedgerZh,
	classRefused:  classRefusedZh,
}

var classReasons = map[string]string{
	classNoMark:   reasonQuote,
	classNoClose:  reasonQuote,
	classNoLedger: reasonData,
	classRefused:  reasonInput,
}

// hints are the plain-language gloss written next to a jargon label.
var hints = map[string]string{
	"rent":       ledgerHintRentZh,
	"time":       ledgerHintTimeZh,
	"move_cost":  ledgerHintMoveCostZh,
	"direction":  ledgerHintDirectionZh,
	"iv_remark":  ledgerHintIVRemarkZh,
	"unsplit":    cardHintUnsplitZh,
	"entry":      ledgerHintEntryZh,
	"exit":       ledgerHintExitZh,
	"total":      ledgerHintTotalZh,
	"assigned":   ledgerHintAssignedZh,
	"ledger":     cardHintLedgerZh,
	"difference": cardHintDifferenceZh,
}
