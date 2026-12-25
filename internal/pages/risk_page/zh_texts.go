package risk_page

// Chinese texts of the page; this file is the one door for them (cmd/ot/english_test.go).
const (
	// pageTitle is a format: the alias of the account whose risk the page shows; the family total is on the
	// household page.
	pageTitle = "账户风险（账户 %s）"

	// textNoQuoteStructures is a format: the count of structures left out for lack of a quote.
	textNoQuoteStructures = "%d 个期权组合因缺报价未计入 Delta 和 Vega；Delta 和 Vega 为其余组合之和"

	pageSentence = "Delta 和 Vega 来自最新采集；贝塔加权 Delta、波动率区间和标准风险指标尚未建成：没有任务存储贝塔、基准指数价格或风险指标。"
	vegaTitle    = "按到期日的 Vega"

	titleDelta   = "按标的的美元 Delta（等值股票市值）"
	titleBeta    = "贝塔加权 Delta"
	titleSigma   = "波动率区间"
	titleMetrics = "标准风险指标"

	meaningDelta = "美元 Delta = 股数 Delta × 标的现价：标的涨 1% 约赚/亏 美元 Delta 的 1%；标的名后为股数 Delta。"
	meaningVega  = "Vega：波动率变动 1 个点，期权盈亏变多少美元。"
	meaningBeta  = "贝塔加权 Delta：把各标的的 Delta 按 贝塔 折算为基准指数的 Delta。"
	meaningSigma = "波动率区间：一个和两个标准差下的盈亏范围。"

	headName     = "标的"
	headBeta     = "贝塔"
	headDelta    = "美元 Delta"
	headExpiry   = "到期日"
	headWeighted = "加权 Delta"

	benchmarkText = "基准指数：未存储价格"
	sigmaAria     = "波动率区间：尚未建成"

	textNotBuiltBeta    = "贝塔加权 Delta 尚未建成：没有任务存储各标的的贝塔或基准指数价格"
	textNotBuiltSigma   = "波动率区间尚未建成：如何由已存储的隐含波动率 IV 定义，还没有设计"
	textNotBuiltMetrics = "标准风险指标尚未建成：没有任务存储风险指标来源"
	textMetricsMissing  = "尚未建成"
	labelMetricsMissing = "标准风险指标"

	textNoReader   = "没有读取器：暂无数据"
	textNoCapture  = "该账户还没有采集"
	textUnknown    = "未知账户"
	textDeltaGap   = "部分 Delta 无法计算"
	textVegaGap    = "部分 Vega 无法计算"
	textNoRate     = "没有存储 JPY 汇率：日元期权组合的 Vega 无法折算为美元"
	textOtherKinds = "无法识别的期权组合未计入风险"
	textStale      = "最新采集太旧：暂无数据"
	textNoExpiry   = "没有到期日的期权组合未计入风险"
	textStaleLabel = "按采集日 "
	textNoVega     = "没有期权组合计入 Vega"

	// unit text of a Vega cell and of the Vega total.
	unitVega = " 美元/每波动率 1 点"

	// textPerPercent is a format: the gain or loss of 1% of the underlying's move, with the unit.
	textPerPercent = "；每 1%% 约 %s"
	// textShareDelta joins the underlying and its share Delta in a row name; textShareGap stands for an unreadable one.
	textShareDelta = "　股数 Delta "
	textShareGap   = "无法计算"
	// textTotalSeparator joins the parts of a stress figure text.
	textTotalSeparator = "；"

	// The coverage of the Delta total: the underlyings (stocks) it counts and misses.
	textCoverageCounts = "计入 %d 只，缺 %d 只"
	textCounted        = "计入 %d 只"
	textMissing        = "缺 %d 只"
	textCodesInNotes   = "，代码见页末说明"
	// why an underlying is missing; textOldClose is a format: the day of its newest close.
	textNoSpot      = "（缺现价）"
	textOldClose    = "（缺现价，最新收盘 %s）"
	textNoFx        = "（缺汇率）"
	textNotComputed = "（无法计算）"
)

// Texts of the stress block (FINRA 4210 ladder of the book_risk job).
const (
	titleStress = "压力情景"
	// meaningStress explains the block; the range comes from book_risk.
	meaningStress   = "按 FINRA 4210 阶梯压力：各账户与全家在最坏价格变动下的损失，以及该情形下被指派需要的现金；点开可见阶梯各点。"
	textStressRange = "压力区间取自 book_risk 的类别区间（range_basis）：美股股票类按 FINRA 4210 区间，其他币种沿用同一区间。"

	headStressName   = "账户"
	headStressLoss   = "最坏损失"
	headStressMove   = "最坏情形价格变动"
	headStressAssign = "被指派需现金"
	headStressRatio  = "占超额流动性"
	headStressDay    = "数据日"

	classEquityZh     = "个股"
	classBroadHighZh  = "高波动宽基指数"
	classBroadOtherZh = "宽基指数"

	textStressRatio      = "最坏损失 %s / 超额流动性 %s"
	textStressReadFailed = "压力情景暂无数据：读取 book_risk 结果失败"
	textStressNoData     = "压力情景暂无数据：最近 4 个交易日没有 book_risk 结果"
	textStressUnknown    = "压力情景未知："
	textStressNoBid      = "没有买价，按保守价计入："

	// textPartialSuffix marks an account whose stress is computed over part of its holdings; textPartialLoss is a
	// format: the loss of the counted part; textPartialNote is a format: the account and the holdings left out.
	textPartialSuffix = "（部分）"
	textPartialLoss   = "已计入部分 %s"
	textPartialNote   = "%s 压力为部分结果，未计入：%s"
	textExcludedSep   = "；"
	textReasonColon   = "："
	textNameSep       = "、"
	textMeaningJoin   = "；"
	// reasonZh names why a holding is left out of the stress.
	reasonNoVolZh       = "缺波动率"
	reasonNotInLedgerZh = "不在账本"
)
