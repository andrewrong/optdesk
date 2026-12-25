package option_boards

// The Chinese texts of the live refresh: the price line of the stock page and the pull times of the refresh notice
// (owner 12-17). Constants only; the notice is composed in cmd/ot/live_spot.go from the format strings.
const (
	// ZhSpotLabel opens the price text of a live price and ZhLiveMark closes it after the pull time.
	ZhSpotLabel = "现价 "
	ZhLiveMark  = " 实时"
	// ZhNoticeJoin joins the pull times to the notice; ZhClauseJoin joins the clauses of the pull times.
	ZhNoticeJoin = "；"
	ZhClauseJoin = "，"
	// ZhPullFull is a pull time (full date and seconds) and the same instant in Tokyo.
	ZhPullFull = "%s 拉取（东京 %s）"
	// ZhLiveOpt is the option pull time; ZhLiveOptRange adds the oldest reused rows.
	ZhLiveOpt      = "实时：期权 %s"
	ZhLiveOptRange = "实时：期权最晚 %s，复用较早拉取的行，最早 %s"
	// ZhSpotNone says the price was not pulled; the page keeps the cached price.
	ZhSpotNone = "股价未更新，仍显示缓存股价"
	// ZhSpotSame is a price pulled with the options; ZhSpotAt one pulled at another time.
	ZhSpotSame = "股价 %s 同时拉取"
	ZhSpotAt   = "股价 %s %s"
)

// Texts moved out of the code files so that the English guard of cmd/ot holds (glossary wording, R-optdesk-297).
const (
	zhX1  = "周日"
	zhX2  = "周一"
	zhX3  = "周二"
	zhX4  = "周三"
	zhX5  = "周四"
	zhX6  = "周五"
	zhX7  = "周六"
	zhX8  = "无"
	zhX9  = "成交量取自 "
	zhX10 = "（期权链日）"
	zhX11 = "收盘归档"
	zhX12 = "，"
	zhX13 = "1月2日"
	zhX14 = "持仓见 /options/tracking"
	zhX15 = "该标的没有候选行"
	zhX16 = "该标的没有合约"
	zhX17 = "行权价 %s · 乘数 %d"
	zhX18 = "盈亏平衡价 "
	zhX19 = "行权价 × 乘数 "
	zhX20 = "权利金 "
	zhX21 = "%s · %d 天"
	zhX22 = "建议：卖出 1 张 put（按%s bid 估算，次日成交）"
	zhX23 = "风险：股价跌破 %s 会被指派"
	zhX24 = "流动性：成交量 %s · 未平仓量 %s"
	zhX25 = "波动区间：暂无"
	zhX26 = "现价 "
	zhX27 = "行权价 "
	zhX28 = "收盘归档报价；Theta、Gamma、Vega 取自数据日的归档行"
	zhX29 = "到期日"
	zhX30 = "行权价"
	zhX31 = "Θ/天"
	zhX32 = "成交量"
	zhX33 = "年化"
	zhX34 = "★ 该标的排名第一 · 绿色：值得看 · 薄：bid/ask 不全 · 财报：窗口内有财报"
	zhX35 = "%s %s · %d 天"
	zhX36 = "Δ 无"
	zhX37 = "年化 无"
	zhX38 = "年化 "
	zhX39 = "权利金 无"
	zhX40 = "成交量 无"
	zhX41 = "成交量 "
	zhX42 = " · 已过期"
	zhX43 = "IV 无"
	zhX44 = " · HV30 无 · IVP 无"
	zhX45 = "财报 "
	zhX46 = "期权"
	zhX47 = "个股期权"
	zhX48 = "日股期权：后续设计（option-candidates-jp）"
	zhX49 = "没有候选读取器，无法显示"
	zhX50 = "没有候选行：候选任务还没有存入数据"
	zhX51 = "数据日 "
	zhX52 = "，早于今天"
	zhX53 = "候选行不是今天的"
	zhX54 = "数据来自收盘归档报价和候选表"
	zhX55 = "策略：卖 put，只在 bid 线以内"
	zhX56 = "走势 无"
	zhX57 = "隐含波动率取自盈透证券，对应标的本身，期限未注明。"
	zhX58 = "预测值是最近 20、60、120 个交易日已实现波动率的简单平均，各按 252 个交易日年化。"
	zhX59 = "隐含波动率与预测值的期限不一定相同，所以差值是两个可能期限不同的数字之差。"
	zhX60 = "这些数字属于标的，不属于某个行权价或到期日，卖 put 和 covered call 读法相同。"
	zhX61 = "本页不知道下一次财报的波动、偏斜、这个预测对该标的拟合得有多好（见误差行）、提前指派，也不知道隐含波动率的期限。"
	zhX62 = "只显示一次过去的误差，不是历史记录。"
	zhX63 = "隐含波动率高于预测值，差值见上。"
	zhX64 = "隐含波动率低于预测值，差值见上。"
	zhX65 = "隐含波动率与预测值相差不到 1 个波动点。"
	zhX66 = "缺少输入，所以不显示差值，各行写明缺什么。"
)

// Texts of the quote line of a card (R-optdesk-315): where its bid, ask and volume come from.
const (
	zhQSnapshot  = "开盘快照 %s（纽约 %s）"
	zhQRefresh   = "刷新 %s（纽约 %s）"
	zhQSnapNoNY  = "开盘快照 %s"
	zhQRefreshNo = "刷新 %s"
	zhQClose     = "收盘 %s"
	zhQBlocked   = "该行被拦截，不建议卖出：%s"
	zhQGate      = "未通过闸门"
	zhQVolume    = "流动性：成交量 %s（%s）· 未平仓量 %s（%s）"
	zhQSnapDay   = "开盘快照 %s"
	zhQSnapWord  = "开盘快照"
	zhQRefrWord  = "刷新报价"
	zhQCloseWord = "收盘"
)

// Texts of the gate reasons of a blocked card, the wording of the badges of the candidate page.
const (
	zhQGateWhy      = "未通过闸门：%s"
	zhQRStale       = "报价过时"
	zhQRNoOI        = "无未平仓量"
	zhQRLowOI       = "未平仓量低"
	zhQROneSided    = "单边报价"
	zhQRWide        = "报价价差大"
	zhQREarnings    = "到期前有财报"
	zhQRCashShort   = "现金不足"
	zhQRMarginHigh  = "保证金偏高"
	zhQRMarginShrt  = "保证金不够"
	zhQRDelta       = "Delta 超上限"
	zhQRDeltaUnk    = "Delta 未知"
	zhQRNoJPY       = "无日元账户"
	zhQRNoLiveQuote = "没有取到该合约的实时价"
	zhQRNoLiveSpot  = "没有取到正股实时价"
	zhQRRefreshFail = "本次刷新失败"
)

// The Chinese notices and reasons of the live refresh that cmd/ot/live_quotes.go returns to the page (R-optdesk-318).
// The %d / %s verbs are filled by the caller.
const (
	ZhLiveOff          = "实时报价未开启，需用实时报价模式启动服务"
	ZhLiveNoSymbolsPg  = "本页没有标的"
	ZhLiveClosedReason = "休市中"
	ZhLiveNoSymbols    = "没有标的"
	ZhLiveBusy         = "另一次刷新正在进行，请稍后再试"
	ZhLiveReused       = "沿用 %d 秒前的报价"
	ZhLiveReusedTail   = "；沿用 %d 秒前的报价"
	ZhLivePlanFailed   = "读取计划失败，显示已存报价"
	ZhLiveNoPlan       = "今日没有计划"
	ZhLiveRateLimit    = "每小时最多刷新 %d 次，显示已存报价"
	ZhLiveNoGateway    = "行情服务连不上，显示已存报价"
	ZhLiveFresh        = "%d/%d 条报价为最新"
	ZhLiveFromStored   = "，%d 条来自%s"
	ZhLiveArchive      = "收盘存档"
	ZhLiveClosedStored = "休市中；已存报价时间 %s"
	ZhLiveClosedNone   = "休市中；没有已存报价"
)

// The advice and the yield of a put that is in the money.
const (
	zhITMAdvice   = "不建议卖出：行权价高于现价（价内）"
	zhATMAdvice   = "不建议卖出：行权价等于现价（价内）"
	zhITMYield    = "价内，不计"
	zhNoTier      = "没有判定，不给建议"
	zhCheckAdvice = "待查：%s"
	zhNoSale      = "不建议卖出：%s"
	zhReasonJoin  = "、"
)

// The quote times of a JP stock.
const (
	zhQSnapTokyo    = "开盘快照 %s（东京 %s）"
	zhQRefreshTokyo = "刷新 %s（东京 %s）"
)
