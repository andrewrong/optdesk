package structures_page

// The reasons a multi-leg unit of kind other was made, one line each, written in the note of the page.
const (
	// reasonPutCallOneExpiry: a put and a call at one expiry.
	reasonPutCallOneExpiry = "同一到期日同时持有put和call"
)

// The texts of the Ex-dividend cell of the list (Decision 7 of docs/design/option-pages-r8.md).
const (
	exNoReaderText = "没有除息数据来源"
	exPassedText   = "除息日已过，等待下次采集"
	exNoRowText    = "没有除息预期记录（该股可能不派息，或尚未采集）"
)

// The line of the page note that names the close behind each distance.
const (
	closeNotePrefix = "距现价所用价格："
	closeWord       = "收盘"
	printWord       = "最近成交"
	closeNoteSep    = "；"
)

// The sentence under the title of the page: the counts and the alias are put between the parts.
const (
	totalSentenceHead = "共 "
	totalSentenceMid  = " 个持仓结构，本周待决策："
	emptySentenceHead = "账户 "
	emptySentenceTail = " 当前没有持仓结构"
)

// The parts of the note line written by noteOf.
const (
	otherNote         = "未识别的结构，按单腿逐条列出"
	noReaderNote      = "账本或交易日读取器未连接（no_reader）"
	noCaptureNote     = "没有持仓快照，未与报表比对"
	oldCaptureNote    = "持仓快照已超过 3 个交易日，未与报表比对"
	noAccountNote     = "持仓快照读取器未连接（no_reader），未与报表比对"
	captureOnlyPrefix = "尚未进入报表的持仓："
	ledgerOnlyPrefix  = "报表中有而持仓快照缺失的持仓："
)

// The gloss of each recognised kind: what the legs are, nothing on premium. detail.go maps them by kind;
// the door allows const declarations only.
const (
	glossPutDebitSpread    = "买入较高行权价put、卖出较低行权价put，同一到期日"
	glossCallDebitSpread   = "买入较低行权价call、卖出较高行权价call，同一到期日"
	glossCalendarSpread    = "同一行权价、同一权利方向，买卖两腿到期日不同"
	glossDiagonalSpread    = "同一权利方向，买卖两腿行权价和到期日都不同"
	glossLongStraddle      = "同一到期日、同一行权价，同时买入call和put"
	glossShortStraddle     = "同一到期日、同一行权价，同时卖出call和put"
	glossLongStrangle      = "同一到期日，买入较低行权价put和较高行权价call"
	glossShortStrangle     = "同一到期日，卖出较低行权价put和较高行权价call"
	glossIronCondor        = "同一到期日，卖出内侧put和call、买入外侧put和call，共四腿"
	glossReverseIronCondor = "同一到期日，买入内侧put和call、卖出外侧put和call，共四腿"
	glossCollar            = "持有正股，买入put并卖出call"
)

// The texts of the spread legs page (docs/design/spread-legs.md, Decision 10).
const (
	spreadsTitle        = "价差腿"
	spreadsGroupSpreads = "价差组合"
	spreadsGroupOther   = "未识别"
	spreadsStaleHead    = "数据日 "
	spreadsNoReader     = "价差腿的账本、交易日读取器或计算器未连接（no_reader）"
	spreadsUnknownAcct  = "未知账户"
	spreadsEmptyHead    = "账户 "
	spreadsEmptyTail    = " 当前没有价差组合"
	spreadsSentenceHead = "共 "
	spreadsSentenceMid  = " 个组合，另有 "
	spreadsSentenceTail = " 个单腿持仓不在此页（见“持仓结构”页）；按到期天数由近到远排列。"
	spreadsNote         = "净收入 = 各腿（-数量 x 开仓价 x 合约乘数）之和，只含开仓价，不含手续费和平仓。"
	spreadsLegHeads     = "腿列：数量（负数为卖出）、行权价、开仓价（成交时的价格）。"
	spreadsExpiryHead   = "到期 "
	spreadsDaysOpen     = "（"
	spreadsDaysClose    = " 天）"
	spreadsCreditUnit   = " 美元"
	spreadsBreakJoin    = " 和 "
	spreadsNoOpenPrice  = "无开仓价"
	spreadsUnnamedLine  = "匹配器未能命名这组腿"
	spreadsReasonOpen   = "（"
	spreadsReasonClose  = "）"
)

// The gap texts of a figure cell, by reason.
const (
	gapTextMissingInput = "有一条腿缺开仓价"
	gapTextUnsupported  = "非美元，此页不算"
	gapTextNoRule       = "此结构没有这项规则"
	gapTextNoData       = "暂无数据"
	gapTextCallMaxLoss  = "无上限规则（含股票，此页不算）"
	gapTextCallBreak    = "没有盈亏平衡价（含股票，此页不算）"
)

// The reason sentences of gapTexts, by reason code (cells.go).
const (
	gapTextMissingQuote = "没有报价"
	gapTextStaleQuote   = "报价已过期"
	gapTextForeign      = "非美元合约，未换算"
	gapTextNoRuleFigure = "此结构没有这项数据"
	gapTextNoDataReason = "暂无数据"
	gapTextMissingIn    = "缺少输入"
	gapTextNoReader     = "读取器未连接"
	gapTextNoLimit      = "无上限"
)

// The captions of the tiles of the detail page and the break-even sentences of breakEvenCaption.
const (
	captionPnL             = "按中间价估值"
	captionAtExpiry        = "到期时"
	captionExpiryPrice     = "到期时标的价格"
	captionLosesBelow      = "到期价低于此价时亏损"
	captionLosesAbove      = "到期价高于此价时亏损"
	captionProfitsBelow    = "到期价低于此价时盈利"
	captionProfitsAbove    = "到期价高于此价时盈利"
	captionNoBreakEven     = "没有单一盈亏平衡价"
	captionLegByLeg        = "逐腿列出，没有单一盈亏平衡价"
	hintStrike             = "合约的行权价"
	hintShortStrike        = "卖出腿的行权价"
	hintLongStrike         = "买入腿的行权价"
	hintBreakEven          = "到期盈亏为零时的标的价格"
	hintOtherLevel         = "关键价位"
	notOpenText            = "该结构已不在持仓中"
	cannotReadText         = "无法读取持仓结构"
	capNoteHead            = "只显示前 "
	legsNoteTail           = " 条腿"
	fillsNoteTail          = " 条成交记录"
	fillsCannotBeShownText = "部分成交记录无法显示"
)

// The sides of a leg.
const (
	sideShortPut  = "Short put"
	sideLongPut   = "买入 put"
	sideShortCall = "卖出 call"
	sideLongCall  = "买入 call"
	sideOther     = "腿"
)

// The kind names with their gloss.
const (
	kindPutSpread         = "put 价差"
	glossPutSpread        = "卖出价格较高的put、买入价格较低的put"
	kindCallSpread        = "call 价差"
	glossCallSpread       = "卖出价格较低的call、买入价格较高的call"
	kindPutDebitSpread    = "put 借方价差"
	kindCallDebitSpread   = "call 借方价差"
	kindCalendarSpread    = "日历价差"
	kindDiagonalSpread    = "对角价差"
	kindLongStraddle      = "买入跨式"
	kindShortStraddle     = "卖出跨式"
	kindLongStrangle      = "买入宽跨式"
	kindShortStrangle     = "卖出宽跨式"
	kindIronCondor        = "铁鹰"
	kindReverseIronCondor = "反向铁鹰"
	kindCollar            = "领口"
	kindCoveredCall       = "covered call"
	glossCoveredCall      = "持有正股、卖出call"
	kindOther             = "未识别"
	kindShortPut          = "Short put"
	kindNakedCall         = "裸卖 call"
	kindLongPut           = "买入 put"
	kindLongCall          = "买入 call"
	moneyIn               = "价内"
	moneyOut              = "价外"
	moneyAt               = "平值"
	glossOther            = "匹配器未能命名的一组期权腿"
	kindUnknown           = "其他结构"
	glossUnknown          = "此类型没有说明"
)

// The Chinese parts of the titles of the list and detail pages.
const (
	zhPageTitle   = "持仓结构"
	zhDecideTitle = "本周待决策"
	zhOthersTitle = "其他结构"
	zhLegsTitle   = "腿明细"
	zhPayoffTitle = "到期盈亏"
	zhGreeksTitle = "希腊值"
	zhLevelsTitle = "关键价位"
)

// labelWithStock marks the payoff curve of a covered call, which includes its shares; labelSep follows it.
const (
	labelWithStock = "含正股"
	labelSep       = "；"
)

const (
	linkPnL        = "盈亏拆分"
	linkSpreadLegs = "价差腿"
	linkTracking   = "跟踪"
	dteExpiredText = "已到期"
	dteDaysFmt     = "%d 天"
	usageHead      = "保证金占用 "
	hintEarnedFmt  = "已赚 %d%%，可考虑平仓"
	hintNearText   = "临近到期"
	hintLongHold   = "长期持有"
	hintSep        = "；"
	hintItmFmt     = "价内 %s%%"
	hintDeltaFmt   = "delta %s"
	hintDeltaHigh  = "delta 偏高"
	hintLossFmt    = "亏损 %s 倍权利金"
	hintEarnFmt    = "财报 %s 早于到期"
)

// The texts of the open-day candidate block of the detail.
const (
	openCandidatesTitle = "开仓时候选"
	openNotListedText   = "开仓当天不在候选中"
	openBeforeText      = "开仓早于候选记录"
)

const (
	openLegVerb     = "卖出 "
	openLegExpiry   = " · 到期 "
	openStatusHead  = "状态 "
	openReasonHead  = "阻挡原因 "
	openYieldHead   = "年化 "
	openSpotHead    = "现价 "
	openRankHead    = "排名 "
	openStatusOk    = "通过"
	openStatusBlock = "被阻挡"
	openStatusOther = "未知"
	openReasonSep   = "；"
	openFieldSep    = " · "
)

// The Chinese texts of the blocking gate reasons of a candidate.
const (
	gateReasonEarningsBeforeExpiry = "到期前有财报"
	gateReasonNoFit                = "资金不够"
	gateReasonYieldBelowCash       = "年化低于现金利率"
	gateReasonEarlyAssignmentRisk  = "提前被行权风险"
	gateReasonNoCurrency           = "没有币种"
	gateReasonNoFreeShares         = "没有可备兑的股票"
	gateReasonBelowFloor           = "行权价低于下限"
	gateReasonNoQuote              = "没有报价"
	gateReasonNoBid                = "没有买价"
	gateReasonNoAsk                = "没有卖价"
	gateReasonBadQuote             = "报价异常"
	gateReasonSmallBidSize         = "买价挂单量太小"
	gateReasonWideSpread           = "买卖价差过宽"
	gateReasonNoOpenInterest       = "没有持仓量"
	gateReasonLowOpenInterest      = "持仓量太低"
	gateReasonStaleQuote           = "报价过期"
	gateReasonFrozenQuote          = "报价冻结"
	gateReasonStaleChain           = "期权链数据过期"
)

// Chinese display texts that sit in code lines; one constant each.
const (
	zhText1  = "已赚比例 "
	zhText2  = "到期前天数 "
	zhText3  = "结构详情"
	zhText4  = "时间线"
	zhText5  = "成交记录"
	zhText6  = "账本与收盘价截至 "
	zhText7  = "结构 "
	zhText8  = "当前盈亏"
	zhText9  = "最大盈利"
	zhText10 = "最大亏损"
	zhText11 = "盈亏平衡价"
	zhText12 = "合计"
	zhText13 = " · 到期 "
	zhText14 = " · 账户 "
	zhText15 = "当前盈亏 "
	zhText16 = "，按中间价估值"
	zhText17 = "当前盈亏：暂无数据"
	zhText18 = "行权价"
	zhText19 = "卖出腿行权价"
	zhText20 = "买入腿行权价"
	zhText21 = "开仓"
	zhText22 = "平仓"
	zhText23 = "到期"
	zhText24 = "被行权"
	zhText25 = "行权"
	zhText26 = "买入"
	zhText27 = "卖出"
	zhText28 = "时间未知"
	zhText29 = "图表价格范围 "
	zhText30 = " 至 "
	zhText31 = "，没有波动率输入，不是一个标准差区间"
	zhText32 = "到期盈亏图，价格 "
	zhText33 = "，盈亏平衡价 "
	zhText34 = "，现价 "
	zhText35 = "券商模型值，没有报价日"
	zhText36 = "券商模型值，取自 "
	zhText37 = "（每股）"
	zhText38 = "合计（含合约数和乘数）"
	zhText39 = "开仓日"
	zhText40 = "到期日"
)
