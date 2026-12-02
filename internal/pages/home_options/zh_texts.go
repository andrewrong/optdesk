package home_options

// The Chinese sentences of the options card. The definition of the figures (unit, scope, currency, fees) is
// stated by optionresult.Income.Basis; the texts here only place it.
const (
	textMaxLoss    = "最大亏损需要组合结构，账本没有给出"
	asOfText       = "Ledger as of "
	noteDefinition = "口径："
	noteMerged     = "所有账户合并，结果页只显示一个账户。"

	captionSeries = "%s；已平仓的卖出期权按平仓月份（今年内），开仓权利金与已实现盈亏；%s"
)

// The Chinese sentences of the card: the subtitle, the say, the labels, the gap reasons and the tile captions.
const (
	subtitle      = "来自交易账本"
	sayNone       = "期权账本：暂无记录。"
	sayNoSold     = "账本：今年暂无已平仓的卖出记录。"
	sayPremium    = "今年已平仓卖出期权的权利金合计 "
	sayPremiumEnd = "。"
	textNoRows    = "账本：暂无记录"
	textNoReader  = "期权账本：尚未接入"
	textNoSold    = "账本：今年暂无已平仓的卖出记录"
	textNoDay     = "无账本日"
	textNotCents  = "账本金额不是整分，本页不做四舍五入"
	textMonthly   = "按平仓月份的已平仓权利金：暂无数据"
	textNoClosed  = "这个月没有平仓的记录"

	labelSold    = "Sold this month"
	labelClosed  = "Closed premium (YTD)"
	labelOpen    = "Open premium"
	labelMaxLoss = "Max loss"

	textSoldYtd   = "本月新开 %d 批，今年累计 %d 批（开仓批次）"
	textRemaining = "未平仓的卖出结构，不含纯买入"
	textNoOpen    = "账本里没有未平仓的结构"
	textNetPaid   = "净支付，不显示"
	textNoFigure  = "账本没有给出数字"
	textAtLeast   = "至少：%d 个结构没有亏损数字"
	textFxGap     = "汇率缺失或已过期，不换算"
	textNoFactor  = "没有可用汇率（%d 个结构），不换算"
	captionYtd    = "今年累计，扣手续费"
)

// Each format keeps its count first, except the gap lines of the rates, which name the pair first.
const (
	textNotConverted      = "%d 笔因汇率缺口未计入"
	textUnreadable        = "%d 个结构因账本行无法读取未计入"
	textUncovered         = "%d 张卖出看涨期权在账本里没有对应的股数；其余结构至少 %s"
	textCoveredNotCounted = "备兑，不计（%d 张备兑看涨）"
	textReview            = "%d 条账本记录待复核，数字可能不完整"
	textRateUsed          = "%s 汇率 %s（取价时间 %s，汇率日 %s）用于未平仓金额；已平仓按开仓日汇率"
	textGapRate           = "%s 汇率缺失，%d 笔未计入"
	textGapStale          = "%s 汇率已早于最近一个外汇交易日，%d 笔未计入"
	textGapPair           = "币对清单里没有 %s 的币种，%d 笔未计入"
	textGapFlex           = "%s 开仓日早于汇率起始日且没有 Flex 汇率，%d 笔未计入"
	textGapFigure         = "%s 账本数字无法读取，%d 笔未计入"

	scopeNone        = "无账户"
	scopeOne         = "账户 %s"
	scopeMany        = "账户 %s 合并"
	scopeJoin        = "、"
	captionReal      = "已实现 "
	captionKept      = "留存比例 "
	captionMonthReal = "本月已实现 "
)
