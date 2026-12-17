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

// The parts of the note line written by noteOf; the option term Flex stays English.
const (
	otherNote         = "未识别的结构，按单腿逐条列出"
	noReaderNote      = "账本或交易日读取器未连接（no_reader）"
	noCaptureNote     = "没有持仓快照，未与 Flex 比对"
	oldCaptureNote    = "持仓快照已超过 3 个交易日，未与 Flex 比对"
	noAccountNote     = "持仓快照读取器未连接（no_reader），未与 Flex 比对"
	captureOnlyPrefix = "尚未进入 Flex 的持仓："
	ledgerOnlyPrefix  = "Flex 中有而持仓快照缺失的持仓："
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
	spreadsTitle        = "价差腿 Spread legs"
	spreadsGroupSpreads = "价差组合 Spreads"
	spreadsGroupOther   = "Unidentified"
	spreadsStaleHead    = "数据日 "
	spreadsNoReader     = "价差腿的账本、交易日读取器或计算器未连接（no_reader）"
	spreadsUnknownAcct  = "未知账户"
	spreadsEmptyHead    = "账户 "
	spreadsEmptyTail    = " 当前没有价差组合"
	spreadsSentenceHead = "共 "
	spreadsSentenceMid  = " 个组合，另有 "
	spreadsSentenceTail = " 个单腿持仓不在此页（见“持仓结构”页）；按到期天数由近到远排列。"
	spreadsNote         = "净收入 = 各腿（-数量 x 开仓价 x 合约乘数）之和，只含开仓价，不含手续费和平仓。"
	spreadsLegHeads     = "腿列：数量 Qty（负数为卖出）、行权价 Strike、开仓价 Open price（成交时的价格）。"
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
	sideLongPut   = "Long put"
	sideShortCall = "Short call"
	sideLongCall  = "Long call"
	sideOther     = "Leg"
)

// The kind names with their gloss.
const (
	kindPutSpread         = "Put spread"
	glossPutSpread        = "卖出价格较高的put、买入价格较低的put"
	kindCallSpread        = "Call spread"
	glossCallSpread       = "卖出价格较低的call、买入价格较高的call"
	kindPutDebitSpread    = "Put debit spread"
	kindCallDebitSpread   = "Call debit spread"
	kindCalendarSpread    = "Calendar spread"
	kindDiagonalSpread    = "Diagonal spread"
	kindLongStraddle      = "Long straddle"
	kindShortStraddle     = "Short straddle"
	kindLongStrangle      = "Long strangle"
	kindShortStrangle     = "Short strangle"
	kindIronCondor        = "Iron condor"
	kindReverseIronCondor = "Reverse iron condor"
	kindCollar            = "Collar"
	kindCoveredCall       = "Covered call"
	glossCoveredCall      = "持有正股、卖出call"
	kindOther             = "Unidentified"
	kindShortPut          = "Short put"
	kindNakedCall         = "Naked call"
	kindLongPut           = "Long put"
	kindLongCall          = "Long call"
	moneyIn               = "价内 In the money"
	moneyOut              = "价外 Out of the money"
	moneyAt               = "平值 At the money"
	glossOther            = "匹配器未能命名的一组期权腿"
	kindUnknown           = "其他结构"
	glossUnknown          = "此类型没有说明"
)

// The Chinese parts of the titles of the list and detail pages; each is written with the English phrase beside it.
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
	linkPnL        = "盈亏拆分 P&L breakdown"
	linkSpreadLegs = "价差腿 Spread legs"
	linkTracking   = "跟踪 Tracking"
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
