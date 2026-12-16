package home_page

// The Chinese sentences of the overview: the gap line of the page and the calendar gap. A verb keeps its place.
const (
	gapLineNone = "今天没有缺口"
	gapLineOne  = "1 个缺口，在各自的卡片里显示"
	gapLineMany = "%d 个缺口，在各自的卡片里显示"

	// market, day, our hours, IBKR hours.
	calendarGapFmt = "%s %s 本站 %s，IBKR %s"
)

// The Chinese sentences of the today block.
const (
	todayTitle        = "今天要处理"
	decideTitle       = "本周待决策"
	todayNothing      = "今天没有要处理的事"
	noticesGapText    = "提醒页没有生成，今天要处理的事可能不全"
	structuresGapText = "结构页没有生成，本周待决策可能不全"
	cashShortFmt      = "%s：所需现金 %s，可用 %s，缺 %s"
	decideMoreFmt     = "还有 %d 个，见结构页"
)

// Fact labels of a cash_short notice (the Chinese part of the label) and the separator of a notice line.
const (
	noticeSep     = "："
	factDue       = "所需现金"
	factAvailable = "可用现金"
	factLeft      = "剩余现金"
)

// Fact labels of a margin_usage notice, its line and the prefix of the estimate source text.
const (
	factUsage      = "当前占用"
	factProjected  = "行权后占用"
	factWarn       = "提醒阈值"
	factAct        = "处理阈值"
	factSource     = "来源"
	usageFmt       = "%s：保证金占用 %s → 行权后 %s（阈值 %s/%s）"
	usageSourceSep = "，"
	estimatePrefix = "估算"
)
