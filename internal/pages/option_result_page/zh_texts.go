package option_result_page

// Chinese texts of the page (docs/design/option-pages-r7.md#10).
const (
	nothingText = "没有已平仓的期权头寸"
	// leadMid sits between the heading and the alias of a lead; leadEnd ends it.
	leadMid        = "，账户 "
	leadEnd        = "：已平仓的期权，各币种分别列出，不相加"
	booksNote      = "券商数字取自 Flex 的 fifoPnlRealized，只作比较，不计入任何数字"
	noKeptNote     = "Retained ratio 没有数值：没有 sell-to-open 权利金可作除数"
	noRealizedNote = "Realized 或 Premium 没有数值"
	// assignment: premium, then shares, then the cost note.
	assignPremium  = "被行权权利金 "
	assignShares   = "，股数 "
	assignEnd      = "；成本仍为行权价，不扣除权利金"
	colon          = "："
	sameBooks      = "一致 "
	differBooks    = "，不同 "
	noBrokerBooks  = "没有券商数字 "
	noneText       = "无"
	unpairedHead   = "未配对的平仓（不计入任何数字）"
	reviewHead     = "待核对的撤销或更正（不计入任何数字）"
	sameLine       = "与券商 realized 一致："
	differLine     = "与券商 realized 不同："
	noBrokerLine   = "没有券商数字："
	tradeUnit      = " 笔"
	emptyMonths    = "没有已平仓的月份"
	emptyRunning   = "没有累计结果"
	emptyEndings   = "没有已结束的头寸"
	endingRealized = "，realized "
	// reconcileGloss says what the two reconciliation figures compare; it names no cause.
	reconcileGloss = "对账说明：Same 表示该笔已实现盈亏与券商 Flex 的 fifoPnlRealized 相等；Differs 表示两者不相等。两者只作比较，不计入任何数字。"
	// scopeNote is followed by the account alias.
	scopeNote = "本页只含账户 "
	// countGloss says what a counted trade is on this page and that the pnl page counts something else.
	countGloss = "计数说明：本页的一笔指账户的一个已平仓头寸，call与put合计，按方向和币种分列；期权盈亏页只计已结束的卖出put批次，两者口径不同，笔数可能不同。"
	// otherAccounts joins the scope note to the other aliases, which are joined by otherSep.
	otherAccounts = "；其他账户："
	otherSep      = "、"

	// Review blocks. Option terms (put, call, Premium, Realized) stay English.
	byUnderlyingTitle = "按标的"
	byUnderlyingNote  = "已结束的期权头寸按标的和币种汇总，put 与 call 合并；Premium 是开仓权利金，Realized 是已实现盈亏。"
	winRateTitle      = "胜率"
	smallSampleNote   = "样本少：已结束不足 20 笔，胜率仅供参考。"
	tradesTitle       = "逐笔（最近 180 天）"
	tradesNote        = "最近 180 天内结束的头寸，按结束日从新到旧。"
	earlyTitle        = "提前平仓 vs 拿到到期"
	earlyNote         = "只含到期日已过、到期前买回平仓的卖出期权。拿到到期的结果 = 权利金 − 到期日标的收盘价算出的内在价值；差额 = 实际已实现 − 拿到到期的结果，正数表示提前平仓更好。"
	earlyMore         = "提前平仓多赚 "
	earlyLess         = "提前平仓少赚 "
	earlyEven         = "提前平仓与拿到到期持平 "
	earlyCountOpen    = "（"
	earlyCountClose   = " 笔）"
	earlyGapText      = " 笔缺到期日标的收盘价，不计入合计"
	gapCell           = "缺口"
	// winRateNote is "已结束 N 笔，其中已实现盈亏大于 0 的 M 笔。": its three parts.
	winRateHead = "已结束 "
	winRateMid  = " 笔，其中已实现盈亏大于 0 的 "
	winRateTail = " 笔。"
	// table headers.
	hdrUnderlying = "标的"
	hdrCurrency   = "币种"
	hdrCount      = "笔数"
	hdrKind       = "类型"
	hdrStrike     = "行权价"
	hdrExpiry     = "到期"
	hdrOpened     = "开仓日"
	hdrClosed     = "平仓日"
	hdrEnding     = "结束方式"
	hdrExpClose   = "到期收盘"
	hdrActual     = "实际已实现"
	hdrHold       = "拿到到期"
	hdrDiff       = "差额"
)
