// zh_texts.go holds the Chinese hint texts of the repeated-failures table (docs/design/repeated-failures.md,
// Decision 8): string constants only, the one door of the English guard of cmd/ot.
package data_health_page

const (
	zhFailuresNote = "本表列出最近 14 个交易日中，至少 3 个不同交易日失败或返回了数据却一条也没保留的键，且该键最新一次完成的运行仍然是失败或空，不是成功：已经恢复的键不会出现。按天数、运行次数、最近日期从多到少排序，每个数据集最多列出 50 个键。"
	zhFailuresNone = "没有键符合规则。被中断或被截断的运行不在这里统计，它们在上面的网格里显示为 expired。"
	zhHiddenPrefix = "另有 "
	zhHiddenSuffix = " 个符合规则的键没有列出（每个数据集最多列出 50 个）。"
	zhGapText      = "无法读取重复失败的键，所以失败表是空的，不代表没有失败；覆盖网格不受影响。"

	zhClassRetryable  = "retryable：可重试的错误，例如源站暂时不可用或超时。同一个键在多个交易日反复出现，说明重试没有解决问题。"
	zhClassPermanent  = "permanent：永久性错误，重试不会改变结果，例如请求被源站拒绝或键本身无效。"
	zhClassUnknownCal = "unknown_calendar：任务使用的交易日历未知，运行无法确定交易日。"
	zhClassEmpty      = "empty：源站返回了数据行，但一条也没有保留。对没有新数据的源站，或自己检查结果的任务，这是正常现象；只有当该键同时在网格里是缺口时才值得查看。"
	zhClassOther      = "其他错误类别：运行完成时带有这个错误代码，详细原因只在日志里。"
)

// The since line of a gateway with no connection (docs/design/gateway-down-since.md, Decision 6). The prefix is
// followed by the time; zhGlossNoConnection explains the words in the glossary.
const (
	zhNoConnectionPrefix = "无连接自 "
	zhTermNoConnection   = "无连接"
	zhGlossNoConnection  = "无连接：程序与网关之间的接口连接没有了（网关没有回答、状态是断开或暂时丢失）；“无连接自”后面是程序第一次发现这个状态的时间，不是断开的确切时间。"
)

// The gateway block (docs/design/gateway-health.md, Decision 12): the verdict key stays in each text with its
// meaning beside it. No text names an account or a port.
const (
	zhGatewaySessionUp   = "session_up：与网关的接口连接正常（session 指程序与网关之间的连接）。"
	zhGatewayRetrying    = "session_retrying：与网关的接口连接断了或暂时丢失，程序正在自动重连，不需要你操作。"
	zhGatewayFarmDown    = "farm_down：网关自己报告某个数据服务器（farm，即网关背后的行情或历史数据服务器）断了，程序与网关的连接仍然正常，所以重连没有用：请到这个网关重新登录。"
	zhGatewayUnreachable = "unreachable：这次没有从网关得到可用的状态（没有回答，或回答里的状态无法识别）；这不等于网关已经坏了。"
)

// The running lines above the grid (docs/design/scheduler-per-job.md, Decision 8): the same strings as the
// job console, the English meaning of each beside it.
const (
	// zhStartedFmt: "started 14:02", in the owner's zone.
	zhStartedFmt = "开始于 %[1]s (started %[1]s)"
	// zhDoneOfFmt: "done 12 / 40".
	zhDoneOfFmt = "已完成 %[1]d / %[2]d (done %[1]d / %[2]d)"
	// zhRanUsuallyFmt: "ran X minutes, usually Y minutes".
	zhRanUsuallyFmt = "跑了 %[1]d 分钟，平常 %[2]d 分钟 (ran %[1]d minutes, usually %[2]d minutes)"
	// zhRanNoHistoryFmt: "ran X minutes, no history" (the job has no usual yet).
	zhRanNoHistoryFmt = "跑了 %[1]d 分钟，没有历史 (ran %[1]d minutes, no history)"
	// zhSlowNote: "slow, a notice only".
	zhSlowNote = "偏慢，仅提示 (slow, a notice only)"
)

// The glossary beside the legend of the grid (docs/design/data-health.md, Decision 12): each term stays English
// and its Chinese meaning follows it.
const (
	zhGlossOK         = "ok：运行器把这个键记为已保存；它不是数据行的数量。"
	zhGlossNoValue    = "no_value：源站回答说这个键没有数据。"
	zhGlossExpired    = "expired：运行失败或中途崩溃、没有留下可用记录，运行器在窗口结束时关闭了这个键：这是真正的缺口，不是源站的回答。"
	zhGlossPartial    = "partial：运行留下了可用记录但没有完成这个键，运行器在窗口结束时关闭了它：部分数据可用，与 expired（没有任何可用记录）分开计数。"
	zhGlossMissing    = "missing：运行器预期有这个键，但它不在。"
	zhGlossNotRun     = "not_run：运行器没有记录那一天的计划。"
	zhGlossNone       = "none：这个格子不提供补取。"
	zhGlossButton     = "button：这个格子可以用它的任务运行一次来补取；按钮上写明会启动哪些运行。"
	zhGlossNotRefetch = "not refetchable：没有按钮；格子下面的文字在源站只给出当前数据时写 lost（已丢失），其他情况写格子打印的其他原因文字。"
	zhGlossLedger     = "ledger：运行器的记录，按交易日列出它预期的键和已保存的键。"
	zhGlossSessionDay = "session day：该数据集的交易所日历开市的一天。"
	zhOverwriteNote   = "补取按键覆盖，不保留之前的值（a repair overwrites by key and keeps no earlier value）。"
	zhCoverageGapText = "无法读取运行器的覆盖记录（ledger），所以不显示任何数据集。"
)

// The lost reason and the late-source note of a cell: the English meaning beside each.
const (
	lostText = "已丢失：数据源只提供当天的数据 (lost: the source gives only the present)"
	lateText = "数据源晚一天发布：FRED（美联储数据服务）在次日才公布当天的点 (the source publishes a day later: FRED, the Federal Reserve data service, posts a day's point on the next day)"
)

// The data check block (docs/design/data-check.md, Decisions 12, 13): Chinese only; a rule id stands beside its
// label and a dataset id stands alone.
const (
	zhDataCheckTitle   = "数据检查"
	zhDataCheckNote    = "每天检查一次已保存的数据有没有错误的值和没有被发现的缺口；目前只报告，不修改任何数据。"
	zhDataCheckNone    = "还没有数据检查的结果。"
	zhDataCheckGapText = "无法读取数据检查的结果，所以不显示这一块，不代表没有问题；其余部分不受影响。"

	zhSevError   = "错误"
	zhSevWarn    = "缺口"
	zhSevUnknown = "无法判断"

	zhGlossSevError   = "错误：数据检查发现已保存的数据里有错误的值，却被当作好数据保存了。"
	zhGlossSevWarn    = "缺口：数据检查发现应该有的数据没有保存，或保存得不完整。"
	zhGlossSevUnknown = "无法判断：这条规则这次没有能力判断，例如读不到它需要的数据，不代表数据有问题。"
	zhTermNew         = "新"
	zhEvSep           = "，"
	zhGlossNew        = "新：这个问题在之前已经通知过的检查里没有出现过。"

	zhRuleWhyOther = "数据检查的一条规则发现了这个问题。"

	zhEvOKSame   = "%[1]d 个读数中 %[2]d 个与前一日相同"
	zhEvRowsLate = "%[1]d 行中 %[2]d 行在交易日之后才收到"
	zhEvOther    = "%d 个计数"
	zhEvNone     = "没有计数"
)

const (
	zhLabelReadingRepeat = "读数重复前一日"
	zhLabelOpenLate      = "期权开盘报价晚到"
	zhLabelCandidates    = "候选早于最新设置"
	zhLabelCaptureGap    = "采集缺口"
	zhLabelPlanAbsent    = "缺少计划"
	zhLabelGapUnclosed   = "缺口未补"

	zhWhyReadingRepeat = "一天的读数和前一天完全一样，通常说明源站没有更新，旧值被当作新值保存了。"
	zhWhyOpenLate      = "期权开盘报价在交易日之后才收到，用它算出的结果可能不是那一天的真实情况。"
	zhWhyCandidates    = "候选是在最新设置保存之前算出的，没有按现在的设置重算。"
	zhWhyCaptureGap    = "运行器记录里这一天有缺失或过期的键，这些数据没有保存。"
	zhWhyPlanAbsent    = "这个数据集在这个交易日没有任何计划记录，任务可能根本没有运行。"
	zhWhyGapUnclosed   = "任务记录了这个缺口，超过宽限时间仍然没有补上。"

	zhLabelRuleVersion = "候选的规则版本落后"
	zhLabelEarnings    = "财报日检查失败或突然查不到"
	zhLabelBarShape    = "日线开收价超出最高最低价"

	zhWhyRuleVersion = "规则版本是算候选时那套规则的编号，存的编号和现在代码里的不同，说明这些候选是旧规则算的，需要重算"
	zhWhyEarnings    = "检查出错，或昨天有日期今天一个都没有；提供方没有日期不算问题"
	zhWhyBarShape    = "一根日线的开盘或收盘价必须落在它自己的最高价和最低价之间，不满足就是存错了"

	zhEvNames        = "检查 %d 个"
	zhEvListed       = "查到 %d 个"
	zhEvErrors       = "出错 %d 个"
	zhEvListedBefore = "昨天查到 %[1]d 个，今天 %[2]d 个"
	zhEvBad          = "不合格 %d 根"
	zhEvRowsBad      = "共 %[1]d 根，不合格 %[2]d 根"

	zhEvOK           = "%d 个读数正常"
	zhEvSame         = "%d 个与前一日相同"
	zhEvRows         = "共 %d 行"
	zhEvLate         = "%d 行晚到"
	zhEvHoursBehnd   = "落后 %d 小时"
	zhEvKeys         = "共 %d 个键"
	zhEvMissing      = "缺失 %d 个"
	zhEvExpired      = "过期 %d 个"
	zhEvPartial      = "部分可用 %d 个"
	zhEvMissedWindow = "错过采集时点 %d 个"
	zhEvCells        = "%d 个格子"
	zhEvAgeHours     = "已经 %d 小时没有补上"
	zhEvReadFailed   = "%d 次读取失败"
)

// The option-open block (moved from the retired ops_today page): constants only. The title reads "中文 English".
const (
	zhOptionOpenTitle   = "今日期权开盘运行 Today's option-open runs"
	zhOptionOpenGapText = "无法读取期权开盘的运行记录，所以这一块缺席，不代表没有运行。"
)

// zhOverdueText says that a key is past its publish lag and still empty: it keeps being asked, with backoff.
const zhOverdueText = "已超过最大发布滞后仍为空，仍在退避重试；源没有给出缺失证明前不会放弃"

// zhGapReadFailed follows the label of a dataset whose gaps could not be read: its cells are those of the ledger.
const zhGapReadFailed = "（缺口读取失败）"

// zhNewestReadFailed follows the label of the FRED row when the newest observations could not be read.
const zhNewestReadFailed = "（最新观测读取失败）"

// zhDataCheckRunFmt words the last data check run: its day, its end, the rules it could not judge and the counts.
const zhDataCheckRunFmt = "上次检查日 %s，完成时间 %s；无法判断的规则 %d 条（共 %d 条规则）；问题数：错误 %d，缺口 %d，无法判断 %d。"

// The completion block: the names of its six categories.
const (
	zhCatPrices  = "股票与汇率"
	zhCatOptions = "期权报价"
	zhCatMacro   = "宏观"
	zhCatFilings = "财报、13F 与日历"
	zhCatAccount = "账户"
	zhCatCompute = "计算"
)

// The completion block: the headline, the note of a category and the next time of an item.
const (
	zhHeadlineDone = "今天的数据齐了"
	zhHeadlineOpen = "有 %d 项数据没齐"
	zhNoteDone     = "都齐了"
	zhNoteOpen     = "%d 项没完成"
	zhNextPlanned  = "按计划时间"
	zhNextNever    = "不会自动重试"
	zhNameUnnamed  = "%s 另有 %d 项"
)

// The completion block: why an item is not finished.
const (
	zhWhyRunning  = "正在拉取"
	zhWhyFailed   = "出错，等待重试"
	zhWhyPending  = "等待拉取"
	zhWhyMissing  = "还没拉到"
	zhWhyPartial  = "只拉到一部分"
	zhWhyExpired  = "拉取失败"
	zhWhyUpstream = "在等上游数据"
	zhWhyWindow   = "期权窗口已过"
	zhWhyOutage   = "当时来源断线"
)

// The completion block: why an item was given up, and why one that is waiting has no value. zhReceived finds, in the
// reply of an item, what a pull under its share received of what was expected.
const (
	zhReceived        = `收到 \d+/\d+`
	zhNeverPulled     = "没有拉过"
	zhWhyShortFmt     = "收到了但不够：%s"
	zhWhySourceError  = "来源报错"
	zhWhyNotPublished = "来源还没给"
)

// The completion block: why an item cannot be retried.
const (
	zhNoRetryListed   = "这项只能按计划运行，不能手动重试"
	zhNoRetryPast     = "只能取当天的数据，时间已过"
	zhNoRetrySourceUp = "来源断线，恢复后才能重试"
	zhNoRetryUnnamed  = "清单里没有这些项的名字，列出的项补齐后才会列出并可重试"
)

// The completion block: the names of the jobs.
const (
	zhJobBars          = "日线"
	zhJobBarsHistory   = "日线历史"
	zhJobSpot          = "现价"
	zhJobFx            = "汇率"
	zhJobUnderlying    = "标的识别"
	zhJobOptionEod     = "期权收盘报价"
	zhJobQuotes        = "报价快照"
	zhJobIv            = "隐含波动率"
	zhJobOptionOpen    = "期权开盘报价"
	zhJobOptionPlan    = "开盘采集清单"
	zhJobOptionResolve = "期权合约识别"
	zhJobOptionList    = "期权链清单"
	zhJobFred          = "宏观序列"
	zhJobMacroEvents   = "宏观事件"
	zhJobFundamentals  = "财报数据"
	zhJobEarnings      = "财报日期"
	zhJobDividends     = "股息预期"
	zhJobFilings       = "13F 等文件"
	zhJobCalendar      = "交易日历"
	zhJobHours         = "交易时间通知"
	zhJobAccount       = "账户快照"
	zhJobStatement     = "账户对账单"
	zhJobMarks         = "持仓估值"
	zhJobLedger        = "期权账本"
	zhJobFigures       = "指标计算"
	zhJobCandidates    = "期权候选"
	zhJobRisk          = "组合风险"
	zhJobCheck         = "数据检查"
	zhJobRecon         = "日线对账"
	zhJobOther         = "其他任务"
)

// The refusal of a retry of an item that is not listed.
const ZhRetryHasValue = "这一项已经有值，或不在没完成的清单里，不用重拉"
