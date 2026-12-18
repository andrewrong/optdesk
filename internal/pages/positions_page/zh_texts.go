package positions_page

// TextNoStoredName is the Name cell of a stock whose company name the underlyings registry does not hold.
// Every string literal with a Chinese character of this package is declared in this file.
const TextNoStoredName = "未存储名称"

// The words of the page that read Chinese first with the English beside.
const (
	pageTitle = "持仓"

	titleStocks  = "股票"
	titleOptions = "期权"
	titleTrades  = "最近成交"

	labelAccount = "账户（"

	actionSellOpen  = "卖出开仓"
	actionBuyOpen   = "买入开仓"
	actionSellClose = "卖出平仓"
	actionBuyClose  = "买入平仓"
	actionExpire    = "到期"
	actionExercise  = "行权"

	sellPut  = "卖出看跌"
	buyPut   = "买入看跌"
	sellCall = "卖出看涨"
	buyCall  = "买入看涨"
)

// The labels of the column heads; the slices in strings.go join them to the column ids.
const (
	headCode        = "代码"
	headName        = "名称"
	headOwner       = "持有人"
	headQuantity    = "数量"
	headCost        = "成本（每股）"
	headPrice       = "最新价（每股）"
	headDay         = "当日结果"
	headUnrealised  = "未实现结果"
	headExpiry      = "到期日"
	headDaysLeft    = "剩余天数"
	headOpenPremium = "开仓权利金"
	headTime        = "时间"
	headAccount     = "账户"
	headAction      = "动作"
	headInstrument  = "标的 · 结构"
	headTradePrice  = "价格"
)

// The sentences, notes and units of the page.
const (
	labelClose = "）"

	textNoReader  = "没有读取器：暂无数据"
	textUnknown   = "未知账户"
	textNoCapture = "该账户还没有采集到持仓"
	textStale     = "最新采集已超过 3 个交易日"
	textStaleData = "账户数据日 "

	textNoMark       = "没有价格：暂无数据"
	textNA           = "n/a"
	textDayProfit    = "当日结果需要前一交易日价格：暂无数据"
	textNoLedger     = "不在期权账本里：暂无数据"
	textAmbiguous    = "期权账本里有多条记录：暂无数据"
	textBadExpiry    = "无法读取到期日：暂无数据"
	textBadNumber    = "无法读取数字：暂无数据"
	textCurrency     = "不支持该币种：暂无数据"
	textNoTime       = "成交时间未知"
	textNoPrior      = "没有更早的采集：动作暂无数据"
	textManyFills    = "当天该合约有多笔成交：动作暂无数据"
	textNoTrades     = "最近 30 个交易日没有成交"
	textSkippedStart = "已跳过："
	textSkippedEnd   = " 行数量无法显示，未列出"

	textBehindStart = "期权账本落后于采集；账本里未平仓、账户未持有："

	sentenceStocks    = "股票 "
	sentenceRows      = " 行，期权 "
	sentenceLegs      = " 条腿。"
	sentenceNothing   = "没有持仓。"
	textStatementNote = "；该账户没有实时网关。"
	textStatementFrom = "来自券商对账单，日期 "
	textBarStart      = "最新价："
	textBarMid        = "，取自最近一次存储收盘价（当日最后成交价），日期 "
	textBarEnd        = "；当日未收盘的价格可能变化"
	textClosedStart   = "没有当日结果："
	textClosedMid     = "，市场休市日 "
	textNoHeld        = "没有持仓"

	unitContract     = " 张"
	unitShare        = " 股"
	textAndMoreStart = " 等 "
	textAndMoreEnd   = " 个"
	perShare         = "/股"
	textLedgerNewest = "；账本最新记录 "
)
