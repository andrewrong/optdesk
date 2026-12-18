package macro_page

// The Chinese hints of the page. This is the only file of the package with Chinese text;
// TestHintsOnlyInZhTexts fails on any other. The web prints a hint as it is.
// The labels of the source of a value on the index_iv lead row.
const (
	labelFred = "FRED"
	labelIBKR = "IBKR指数日线"
)

const (
	hintTbill     = "三个月美国国债收益率（3-month Treasury yield），就是无风险现金利率；卖期权的收入要拿它来比，它高时现金本身就有回报。"
	hintHySpread  = "高收益债信用利差（HY OAS，high yield option-adjusted spread；ICE BofA，FRED BAMLH0A0HYM2）：越大说明市场越怕违约，常在股市下跌前后走阔；这里只提示，不挡单。"
	hintNextEvent = "期权窗口内的重大事件（CPI、非农、PCE、GDP、联储议息、日本央行议息）：合约跨过这一天，要把事件风险算进去。"
	hintIndexIV   = "指数隐含波动率（VIX、VXN、RVX，FRED收盘值，不是实时报价）：越高权利金越贵，卖方收入高，风险也高。"
	hintWindow    = "“窗口内”指到期日不超过期权最长到期天数（默认 45 天）。"

	hintDFF      = "联邦基金有效利率（EFFR，effective federal funds rate），美联储政策利率的实际水平，短期资金的价格。"
	hintDGS2     = "两年期美国国债收益率（2-year Treasury yield），反映市场对未来一两年政策利率的预期。"
	hintDGS10    = "十年期美国国债收益率（10-year Treasury yield），长期利率的基准，也影响估值。"
	hintT10Y2Y   = "十年减两年国债利差（2s10s，2s10s spread）；为负是倒挂，常被当作衰退预警，只作参考。"
	hintT10Y3M   = "十年减三个月国债利差（10y-3m，10y-3m spread）；同样是曲线形状，倒挂更受联储关注。"
	hintT10YIE   = "十年期盈亏平衡通胀率（breakeven，breakeven inflation），市场隐含的未来十年通胀预期。"
	hintNFCI     = "芝加哥联储金融状况指数（NFCI，Chicago Fed national financial conditions index）；0是平均，越高金融环境越紧。"
	hintDTWEXBGS = "美联储广义美元指数（DXY，US dollar index）；美元走强常对应全球流动性收紧。"
	hintDEXJPUS  = "美元兑日元（USD/JPY）；日元急升常伴随套利交易平仓，波动放大。"
	hintIRLTJP   = "日本十年期国债收益率（Japan 10-year government bond yield；OECD 经 FRED，月度）。"
)

// The hint of the event columns: previous and actual are the last published figure and the release, the figure kinds
// (y/y 同比, m/m 环比, NFP 非农月增, FOMC 目标区间), the latest vintage and the missing consensus.
const hintEventValues = "前值/公布值：CPI、PCE、PPI为同比，零售为环比，非农为月增（千人），联储为目标区间；均为FRED最新版本；共识预期没有免费可靠来源，不显示。"

// The sentences under the page title (with and without the ease and the events) and the two notes of the page.
const (
	sentenceNone     = "宏观指标取自已存的序列；宽松度与事件：暂无数据。"
	sentenceNoEase   = "宏观指标取自已存的序列；事件：暂无数据。"
	sentenceNoEv     = "宏观指标取自已存的序列；宽松度：暂无数据。"
	sentenceEaseEv   = "宏观指标取自已存的序列。"
	noteEventDates   = "日期来自 FRED 发布日历与各央行日程；发布时刻为通常时刻，读取日另注。"
	noteLatestPeriod = "每个指标取其序列已存的最新一期；没有存档的序列显示 n/a。"
)

// The lead note, the two page sentences of the liquidity block, the notes of two of its taps and the zero line of the NFCI
// sentence. The zero line follows an English clause of the sentence, so it carries no full stop of its own.
const (
	leadNote         = "仅供查看，没有任何规则读取这里的内容。"
	sentenceLiq      = "资金与信用背景，来自已存的序列；事件：暂无数据。"
	sentenceLiqEv    = "资金与信用背景，来自已存的序列。"
	noteNetLiquidity = "这是从业者自拟的指标，没有证据表明它领先价格。"
	noteStlfsi       = "0 是 1993 年末以来的平均水平；高于 0 表示压力高于平均。"
	zeroLineNFCI     = "高于 0 表示比平均更紧"
)

// The gap texts of the event calendar: the four prefixes of the kind lines, the endings of a line cut to the length limit,
// and the line of the events that are not shown (the day, the number shown, the total).
const (
	gapPrefixStale      = "日期已超过 10 天："
	gapPrefixNone       = "没有存放日期："
	gapPrefixHeld       = "已存的日期保留，来源这次给的更短："
	gapPrefixNotEntered = "未录入："
	gapMoreAfterPrefix  = "另有 %d 项"
	gapMoreAfterList    = "，另有 %d 项"
	gapEventsNotShown   = "%s 之后的事件没有全部显示：共 %[3]d 项，已显示 %[2]d 项"
)

// The gap texts of the event value cells and of the indicator unit. The first two take the id and the label.
const (
	gapValueNoNumber   = "%s %s 源未公布（已存档但没有数值，如停摆空缺）"
	gapValueNotStored  = "%s %s 没有存档"
	gapEventDateUnread = "事件日期读不出来"
	gapEarlierEstimate = "更早的估计值没有存档（只保留最新版本）"
	gapNotYetReleased  = "尚未发布"
	gapNotYetPublished = "FRED 尚未发布"
	gapReadFailed      = "缺口读取失败，未判断是否滞后：%v"
	gapUnitUnknown     = "单位未知"
	gapLatestStored    = "最新存档：%s"
)

// The title of the event table and the release-time texts of its rows; the clock times and the zone codes stay as they are.
const (
	eventsTitleFormat = "近 %d 天与未来 %d 天"
	whenET830         = "通常 8:30 ET"
	whenET1000        = "通常 10:00 ET"
	whenET1630        = "通常 4:30 pm ET"
	whenET1400        = "通常 2:00 pm ET"
	whenJSTMidday     = "通常中午前后 JST，日期按 JST"
	whenDateOnly      = "仅日期"
	whenHighSuffix    = "，重要"
	whenReadPrefix    = "，读取于 "
)

// The page title, the card titles and the two status labels of an indicator row: the Chinese word with the English beside it.
const (
	title           = "宏观"
	easeTitle       = "宽松度"
	eventsTitle     = "本周和下周"
	indicatorsTitle = "指标"
	notesTitle      = "说明"
	labelOnTime     = "按时"
	labelLate       = "延迟"
)

// The text of the three liquidity rows (liquidity_views.go).
const (
	zhClose         = "）"
	zhOpen          = "（"
	zhDrain         = "谁在抽水"
	zhFired         = "触发"
	zhFormula       = "公式版本"
	zhInputMissing  = "：输入缺失"
	zhLevel         = "水位"
	zhMissing       = " 缺失"
	zhNoInput       = "无输入"
	zhNotFired      = "未触发"
	zhReadFailed    = "：读取失败"
	zhReliability   = "可靠性"
	zhReserves      = "准备金"
	zhReservesRatio = "准备金/银行总资产"
	zhSemi          = "；"
	zhSplitGap      = "：拆分不可用（"
	zhStaleLatest   = " 数据过旧，最新 "
	zhThreshold     = "，阈值 "
	zhTight         = "松紧"
	zhUnavail       = "：不可用（"
	zhUnreliable    = "残差超过变化的允许比例，拆分仅供核对"

	zhLiquidityTitle      = "资金与信用背景"
	zhLiquidityBackground = "仅作背景，不影响卖 put"
	zhYiUSD               = "亿美元"
	zhWanYiUSD            = "万亿美元"
	zhWeekReserves        = "本周准备金周三时点(WRBWFRBL) "
	zhJudgedOn            = "按 "
	zhJudged              = " 判定"
	zhNoRatio             = "暂无（总资产未更新）"
	zhTo                  = " 至 "
	zhExcludedSeasonal    = " 为税日/结算日附近，按季节性排除"
	zhRRPDomestic         = "隔夜逆回购(国内)"
	zhResidual            = "残差"
	zhSplitUnreliable     = "拆分不可靠"
	zhSofrIorb            = "SOFR 比 IORB "
	zhLower               = "低 "
	zhHigher              = "高 "
	zhLevelPar            = "持平"
	zhSRFZero             = "常备回购便利用量≈0"
	zhSRFUsed             = "常备回购便利有用量"
	zhSeasonal            = "近期只有月末、结算日的季节性抬升"
	zhFiredRules          = "已触发："
	zhListSep             = "、"
	zhColon               = "："
	zhComma               = "，"
	zhPeriod              = "。"
)

// Short Chinese sentence of each liquidity rule that can appear under "fired".
const (
	zhRuleSpreadAbove = "SOFR 高于 IORB 的幅度超过阈值"
	zhRuleSpreadRun   = "SOFR 连续多日高于 IORB"
	zhRuleSofrUpper   = "SOFR 触及目标区间上沿"
	zhRuleDffAbove    = "联邦基金利率高于 IORB"
	zhRuleSrfAbove    = "常备回购便利用量超过阈值"
	zhRuleSrfCalendar = "常备回购便利用量在月末、结算日之外也偏高"
	zhRuleBaseline    = "季末之后利差仍未回到基线"
	zhRuleAmpleSofr   = "SOFR 低于 IORB"
	zhRuleAmpleRRP    = "逆回购余额充足"
	zhRuleAmpleSRF    = "常备回购便利几乎没人用"
)

// Chinese names of the series that appear in liquidity evidence.
const (
	zhSeriesSOFR   = "担保隔夜融资利率"
	zhSeriesIORB   = "准备金余额利率"
	zhSeriesDFF    = "联邦基金有效利率"
	zhSeriesTarget = "联邦基金目标上限"
	zhSeriesSRF    = "常备回购便利用量"
	zhSeriesRRP    = "隔夜逆回购余额"
	zhSeriesSpread = "利差"
	zhWanUSD       = "万美元"

	zhRuleSrfUsed  = "常备回购便利有用量"
	zhRuleSeasonal = "月末、结算日的季节性抬升"
)

// The words that were English: indicator names, the lead block, the ease block and the liquidity block.
const (
	nameDFF    = "联邦基金有效利率（EFFR）"
	nameDGS3MO = "3 个月期美债收益率"
	nameDGS2   = "2 年期美债收益率"
	nameDGS10  = "10 年期美债收益率"
	nameT10Y2Y = "10 年减 2 年利差（2s10s）"
	nameT10Y3M = "10 年减 3 个月利差（10y-3m）"
	nameT10YIE = "10 年期盈亏平衡通胀率（breakeven）"
	nameHY     = "高收益债利差（HY OAS）"
	nameNFCI   = "芝加哥联储金融状况指数（NFCI）"
	nameDXY    = "广义美元指数（DXY）"
	nameUSDJPY = "美元兑日元（USD/JPY）"
	nameJGB10  = "日本 10 年国债收益率"

	unitTextJPY    = " 日元/美元"
	unitTextPP     = " 个百分点"
	unitTextPoints = " 点"
	textVs         = "，较"
	wordsPrevMonth = "上月"
	words5Weeks    = " 5 周前"
	words5Days     = " 5 个交易日前"
	textNoDataYet  = "暂无数据"

	leadTitle  = "卖 put 的人先看什么"
	noBigEvent = "未来 60 天没有存下的重大事件"
	sourceSet  = "（取自你设置的 max_dte）"
	sourceNone = "（默认值，没有设置）"

	labelTbill       = "3 个月期美债收益率"
	labelHYSpread    = "高收益债利差（HY OAS）"
	labelNextEvent   = "下一个重大事件"
	labelIndexIV     = "指数隐含波动率"
	textNoPointFmt   = "暂无数据：%s 没有已存的点"
	textNoIVPoint    = "暂无数据：VIXCLS、VXNCLS 和 RVXCLS 都没有已存的点"
	textNoDataSuffix = " 暂无数据"
	textOpen         = "（"
	textClose        = "）"
	wordInside       = "在"
	wordOutside      = "超出"
	textNextEventFmt = "%s，%s，%d 天后，%s %d 天期权窗口%s"

	wordTighter    = "偏紧"
	wordSteady     = "中性"
	wordLooser     = "偏松"
	textWeekNoData = "较上周的变化：暂无数据"
	textWeekChange = "较上周 "
	textReadingFmt = "现为 %s，%s；固定刻度 0 至 100。"
	textAriaFmt    = "宽松度 %s，%s，%s；固定刻度 0 至 100，中性区间 %s 至 %s。"

	textEaseNoData     = "宽松度：暂无数据"
	textCalendarNoData = "事件日历：暂无数据"
	textNoDataDay      = "无数据日"
	textDataDayLagFmt  = "数据日 %s，%s（FRED 发布有滞后）"
	textDataDayLateFmt = "数据日 %s，按预期观测已迟到：%s"

	nameEmployment  = "非农就业"
	nameRetail      = "零售销售"
	nameFOMC        = "FOMC 议息"
	nameFOMCMinutes = "FOMC 纪要"
	nameBoJ         = "日本央行议息"
	nameQuarterEnd  = "季末"
	nameUSTax       = "美国企业缴税日"
	enteredBoJ      = "日本央行"
	enteredUSTax    = "美国缴税日"
	textFetchedFmt  = "%s（%s 取得，已过期）"

	textPayrolls    = "非农 "
	textRetailSales = "零售 "
	textGDPFmt      = "GDP %d 年第 %d 季"
	textTarget      = "目标 "
	textNoStored    = " 没有已存的点"

	zhRRP = "隔夜逆回购（RRP）"

	textInputMissing = "有输入缺失"
	textStoredOld    = "已存数据太旧"

	labelReserves         = "准备金"
	labelMoneyMarket      = "货币市场"
	labelCredit           = "信用"
	labelConditions       = "金融状况"
	labelSTLFSI           = "圣路易斯联储金融压力指数"
	labelSTLFSI4          = "圣路易斯联储金融压力指数（STLFSI4）"
	labelResOverAssets    = "准备金占银行资产比例"
	labelResOverAllAssets = "准备金占全部商业银行资产比例"
	labelDiscountWindow   = "贴现窗口"
	labelPrimaryCredit    = "一级信贷"
	labelNetLiquidity     = "净流动性"
	labelReserves4w       = "准备金 4 周变化"
	labelReserves13w      = "准备金 13 周变化"
	labelRRP              = "隔夜逆回购（RRP）"
	labelSofrIorb         = "SOFR 减 IORB"
	labelSofr99           = "SOFR 第 99 百分位"
	labelHYPercentile     = "高收益债利差百分位"
	labelIGSpread         = "投资级债利差（IG OAS）"
	labelBaa10y           = "Baa 级公司债减 10 年美债（Baa-10y）"
	labelNFCI             = "芝加哥联储金融状况指数（NFCI）"

	textWednesday = "，周三 "
	textRRPOf     = "，隔夜逆回购取 "

	textReservesFmt  = "准备金周均(WRESBAL) %s（截至 %s 当周），%s，%s；隔夜逆回购余额 %s（%s）。"
	textSofr99Fmt    = "；SOFR 第 99 百分位 %s%%（%s）。"
	textSofrSplitFmt = "SOFR %s%%（%s），IORB %s%%（%s）；SOFR 比 IORB %s（%s）"
	textSofrSameFmt  = "SOFR %s%%（%s），比 IORB %s，IORB %s%%（%s）"
	textCreditFmt    = "高收益债利差 %s%%（%s），处于已存历史（自 %s 起，%d 天）的第 %d 百分位；投资级债利差 %s%%（%s）；Baa-10y 利差 %s%%（%s）。"
	textNFCIFmt      = "芝加哥联储金融状况指数 %s（截至 %s 当周）；%s。"
	textSpanFmt      = "近 %d 周"
	textUp           = "增加 "
	textDown         = "减少 "
	textFlat         = "持平"
	textYiUSD        = " 亿美元"
	textWanYiUSD     = " 万亿美元"
	textLevelWith    = "没有差别"
	textHigher       = "高 "
	textLower        = "低 "
	textBasisPoints  = " 个基点"
)
