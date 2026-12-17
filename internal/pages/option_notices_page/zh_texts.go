package option_notices_page

// Chinese explanation texts of the page.
const (
	// noteHint explains the no-guard note.
	noteHint = "没有拦截记录：持有 call 的拦截检查在快照当天没有为该账户存储判定，因此没有检查任何空头 call 的提前行权或财报风险。"

	// cushionHintHead, cushionHintMid and cushionHintTail wrap the two thresholds of the cushion hint.
	cushionHintHead = "Cushion（保证金缓冲）：券商存储的 Cushion 值。低于或等于 "
	cushionHintMid  = " 时提醒，低于或等于 "
	cushionHintTail = " 时需要处理。"

	// cashGlossZh explains the cash-due table.
	cashGlossZh = "如果当天到期的所有空头 put 都被行权（即你卖出的 put 的买方要求你按行权价买入股票），这就是你买入股票需要支付的现金（行权价 × 合约乘数 × 数量）。"
)

// reasonTextsZh are the sentences of the known guard reason codes.
const (
	reasonEarningsZh   = "财报日在到期日之前"
	reasonAssignmentZh = "除息日之前有提前行权风险"
	reasonFloorZh      = "行权价低于卖出价格下限"
	reasonCashShortZh  = "剩余现金 = 可用现金 - 到这一天为止所有到期的空头 put 被行权（买方要求你按行权价买入股票）需要的现金；是累计的，不是只算这一天。"
)

// Titles and labels are Chinese.
const (
	pageTitle           = "期权提醒"
	titleExpiryToday    = "今日到期"
	titleExpiryNear     = "即将到期"
	titleCallGuard      = "持有的 call 被拦截检查拦下"
	titleEarningsInside = "财报日在到期日之前"
	titleAssignmentSeen = "疑似被行权"
	titleCushionLow     = "Cushion 偏低"
	titleCaptureStale   = "持仓快照过旧"
	titleCashShort      = "现金不足"
	titleMarginUsage    = "保证金占用偏高"
	titleMarginIdle     = "资金闲置"

	labelEarnings    = "财报日"
	labelCaptureDay  = "快照日"
	labelSessionDays = "相隔交易日"
	labelCurrency    = "币种"
	labelAvailable   = "可用现金"
	labelDue         = "所需现金"
	labelLeft        = "剩余现金"
	labelShortDays   = "不足的天数"
	labelSource      = "来源"
	labelCurrent     = "当前占用"
	labelProjected   = "行权后占用"
	labelUsageWarn   = "提醒阈值"
	labelUsageAct    = "处理阈值"
	labelUsageIdle   = "闲置阈值"
	labelMissing     = "缺收盘价"
)

// Texts of the margin usage line and the source fact.
const (
	usageHead       = "保证金占用 "
	usageArrow      = " → 行权后 "
	usageLimitOpen  = "（阈值 "
	usageLimitSep   = "/"
	usageLimitClose = "）"
	estimateText    = "估算（按报表持仓，数据日 %s）"
	realText        = "券商账户数据"
	usageSep        = "；"
)

// Chinese display texts that sit in code lines; one constant each.
const (
	zhText1 = "；"
	zhText2 = "最近 7 天没有主账户的持仓快照"
	zhText3 = "没有读取器：无法显示"
	zhText4 = "最近 7 天没有该账户的持仓快照"
	zhText5 = "没有拦截记录"
	zhText6 = "账户 "
	zhText7 = " 的持仓快照是 "
	zhText8 = "，不是当天的"
)
