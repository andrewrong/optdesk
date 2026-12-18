package home_macro

// The Chinese note of the macro card.
const noteDates = "事件日期按发布日历排列，不含发布时间。"

// The Chinese words of the macro card. A verb keeps its place in the sentence.
const (
	sayEase          = "宽松度 %s，%s。"
	sayNoEase        = "宽松度：暂无数据。"
	textNoData       = "宽松度：暂无数据"
	textNoReader     = "宽松度：尚未接入"
	textNoWeek       = "较上周的变化：暂无数据"
	textEvents       = "事件日历：尚未接入"
	textNoDay        = "无数据日"
	textEventsUnread = "事件日历：读取失败"
	textNoEvents     = "未来 60 天没有存下的宏观事件"
	textPrevious     = "前值：尚未建成"
	whenDateOnly     = "仅日期"
	weekPrefix       = "较上周 "

	sayNoReserves  = "准备金：暂无数据。"
	textNoReserves = "准备金：暂无数据"
	sayReserves    = "准备金 %s，4 周 %s（%s）。"
)

// The words of the card that were English.
const (
	title = "宏观"

	wordTighter = "偏紧"
	wordNeutral = "中性"
	wordLooser  = "偏松"
	wordWeekly  = "周频"
	wordDaily   = "日频"

	nameEmployment = "非农就业"
	nameFOMC       = "FOMC 议息"
	nameBoJ        = "日本央行议息"

	textPastLimitFmt = "；%s 已超过%s时限（数据日 %s）"
	textTo           = " 至 "
	textStop         = "。"
	textDataDay      = "数据日 "
	textEaseDataDay  = "宽松度数据日 "
	textReadingFmt   = "现为 %s，%s；固定刻度 0 至 100。"
	textAriaFmt      = "宽松度 %s，%s，%s；固定刻度 0 至 100，中性区间 %s 至 %s。"
)
