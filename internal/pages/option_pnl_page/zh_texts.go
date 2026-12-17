package option_pnl_page

// Explanation texts in Chinese (owner request 2026-11-17); labels and numbers stay English.
// Door for Chinese in page code: string constants only. Design: docs/design/candidates-tiers.md#Decisions.
const (
	noQuotesZh        = "该合约在仓位持有期间没有存档报价（报价从 2026-11-07 起才开始存档），所以无法拆分，只显示账本数字。"
	leftOutNoQuotesZh = "多为 2026-11-07 前已结束的仓位，当时还没有报价存档"
	longsTailZh       = " 个买入的 put 仓位已跳过：本页只显示卖出的 put"
	noMarkGapFmtZh    = "%s 在 %d 个交易日内没有存档报价，无法拆分"
)

// Ledger block texts. Design: docs/design/options-pnl-ledger.md#Decisions (7).
const (
	ledgerNoteZh           = "只统计已结束的卖出 put，按结束的月份归月；未结束的仓位不在其中"
	noConclusionZh         = "没有结论：样本太小，不能据此判断这种做法是否赚钱"
	noEndedMonthZh         = "本月没有已结束的仓位"
	ledgerHintRentZh       = "卖保险赚到的钱：时间价值减去波动带来的成本，可与你的预期对比"
	ledgerHintLedgerAllZh  = "已拆分的仓位加上没有存档报价的仓位，按账本数字合计；不受 20 个仓位规则限制"
	ledgerHintTimeZh       = "随着日子过去，期权价值下降；卖方把这部分留在手里"
	ledgerHintMoveCostZh   = "Gamma：股价波动越大，卖出的 put 对你越不利"
	ledgerHintDirectionZh  = "赌股价不跌；这是你的估值判断，不是波动率优势"
	ledgerHintIVRemarkZh   = "隐含波动率（市场对未来波动的定价）变动带来的盈亏；它会回归"
	ledgerHintEntryZh      = "成交价与存档的 mid 之差"
	ledgerHintExitZh       = "买回成交价与存档的 mid 之差"
	ledgerHintTotalZh      = "期权这一侧的盈亏；下面的行权内在价值不包含在内"
	ledgerHintAssignedZh   = "put 被行权时转移到股票上的价值"
	ledgerHintLedgerSaysZh = "账本给出的数字：合计加行权内在价值加差额"
)

// Late entry and folded months. Design: docs/design/option-pages-r7.md#4. {N} and {M} are written by the
// page with strconv.
const (
	lateEntryLotZh  = "这是从成交到第一条存档报价之间的市场波动，不是滑点"
	lateEntryBookZh = "{M} 个仓位中有 {N} 个在第一条存档报价之前成交（报价从 2026-11-07 起存档）"
	foldedMonthsZh  = "无拆分的月份"
	foldedNoteZh    = "2026-11-07 之前没有存档报价，这些仓位只有账本数字，无法拆分"
)

// Hints of the lot cards and the account card that have no ledger twin. The other card hints reuse the
// ledgerHint...Zh constants, so one term has one gloss on the page.
const (
	cardHintUnsplitZh    = "无法求解隐含波动率的步骤；原因写在仓位上"
	cardHintLedgerZh     = "账本给出的该仓位的数字"
	cardHintDifferenceZh = "账本数字减去合计，再减去行权内在价值"
	cardHintAssignmentZh = "合计加行权内在价值等于账本"
)

// Page notes, sample line, gap sentences and short card lines. Design: docs/design/options-pnl-ledger.md#Decisions (7).
// Option terms (IV, mid) and numbers stay as they are.
const (
	modelNoteZh    = "模型：欧式期权的布莱克-斯科尔斯模型，一年按 365 天，不含股息；除息造成的下跌会落在求解出的 IV 里；不模拟提前行权的溢价"
	quoteDayNoteZh = "报价日按账本的算法：卖价大于 0，买价不小于 0，并且有标的价格"
	callsTailZh    = " 个 call 仓位已跳过：本页只显示卖出的 put"

	sampleFewZh  = "拆分的仓位不足 20 个：没有结论，不能据此判断这种做法是否赚钱"
	sampleEnufZh = "拆分的仓位有 20 个或更多"

	gapNoReaderZh      = "没有账本读取器"
	gapNoFlexRowsZh    = "该账户没有券商对账单记录"
	gapNoSessionsZh    = "没有交易日读取器，页面无法判断交易日"
	gapNoQuoteReaderZh = "没有存档报价读取器，页面无法拆分盈亏"

	circularNoteZh  = "未结束仓位的核对是循环的：两边用的都是我们存档的 mid，所以它核对的是成交、佣金和费用，不是市值"
	noBookLineZh    = "这个币种没有可以拆分的仓位"
	noQuoteDaysZh   = "没有存档报价日"
	notComputedZh   = "未计算"
	brokerDiffersZh = "不一致（原因未解释）"

	classNoMarkZh   = "没有存档报价"
	classNoCloseZh  = "没有存档收盘价"
	classNoLedgerZh = "没有存档账本盈亏"
	classRefusedZh  = "输入被拒绝"

	leftOutHeadZh = " 个未计入合计："
	endedLotsZh   = " 个已结束的仓位，"
	splitLotsZh   = " 个已拆分的仓位："
	leftOutOfZh   = "共 "
	leftOutLotsZh = " 个仓位，其中 "

	ledgerSepZh   = "，账本 "
	countUnitZh   = " 个"
	lotsOpenZh    = "的仓位（"
	semiZh        = "；"
	closeZh       = "）"
	noQuoteLotsZh = " 个没有存档报价的仓位（账本 "
	unreconLotsZh = " 个未对上的仓位（账本 "
)

// Labels of the card and ledger lines: Chinese first, English beside; option terms stay in brackets.
const (
	lblLedgerZh     = "账本数字"
	lblOursZh       = "本页与账本之差"
	lblOpenCheckZh  = "未结仓位核对"
	lblAssignZh     = "行权"
	lblBrokerZh     = "账本已实现盈亏对券商"
	lblTimeZh       = "时间价值（Theta）"
	lblMoveZh       = "波动成本（Gamma）"
	lblDirZh        = "方向（Delta）"
	lblIVRemarkZh   = "隐含波动率重估（Vega）"
	lblUnsplitZh    = "未拆分"
	lblEntryZh      = "开仓价对 mid"
	lblExitZh       = "平仓价对 mid"
	lblCommZh       = "佣金"
	lblTotalZh      = "期权盈亏合计"
	lblAssignIntrZh = "行权内在价值"
	lblRentZh       = "租金减波动成本"
	lblSampleZh     = "样本"
	lblAllZh        = "账本盈亏（所有已结束仓位）"
	lblDaysZh       = "天数"
	lblIVZh         = "隐含波动率"
	lblReasonZh     = "原因"
)

// Cash due if assigned line. Design: docs/design/option-pnl-totals.md#Decisions (3, 4).
const (
	cashDueLabelZh   = "若全部被行权需付现金"
	cashDueHintZh    = "卖出的 put 若全部在今天被行权，你要按行权价买入股票，需要的现金；不含已收的权利金，不换算币种"
	cashDueRefusedZh = "无法计算：个别仓位的行权价或张数不是数字"
	cashDueContrZh   = " 张合约 · "
	cashDueLotsZh    = " 个仓位"
)

// Texts that were written inside the code of the page.
const (
	zhLit01 = " · 账本 "
	zhLit02 = "，佣金 "
	zhLit03 = "差额 "
	zhLit04 = "股票按 "
	zhLit05 = " 买入；当天收盘价是 "
	zhLit06 = "，所以内在价值 "
	zhLit07 = " 转到了股票上"
	zhLit08 = "未核对"
	zhLit09 = "，到期 "
	zhLit10 = "卖出 "
	zhLit11 = " 张，开仓日 "
	zhLit12 = "，开仓价 "
	zhLit13 = "（"
	zhLit14 = "）"
	zhLit15 = "券商已实现盈亏未存储"
	zhLit16 = "账本 "
	zhLit17 = "，券商 "
	zhLit18 = "，"
	zhLit19 = "IV 从 "
	zhLit20 = " 到 "
	zhLit21 = "（本页用存档的 mid 求解）   券商存档的 IV "
	zhLit22 = "（仅作比较）"
	zhLit23 = " 个交易日有报价"
	zhLit24 = "个缺口日"
	zhLit25 = "（没有存档的双边报价"
	zhLit26 = "；"
	zhLit27 = "个跨日步骤"
	zhLit28 = "；没有存档利率的日期："
	zhLit29 = "个步骤"
	zhLit30 = "未结"
	zhLit31 = "已平仓"
	zhLit32 = "已到期"
	zhLit33 = "被指派"
	zhLit34 = "已行权"
	zhLit35 = " 账本，已计入 "
	zhLit36 = "个仓位"
	zhLit37 = " = 合计 + 行权内在价值 + 差额 ("
	zhLit38 = "合计 "
	zhLit39 = " + 行权内在价值 "
	zhLit40 = "按月份"
	zhLit41 = "按公司"
	zhLit42 = "账本"
	zhLit43 = "个未结仓位"
	zhLit44 = "个已拆分的仓位"
	zhLit45 = "个已结束的仓位"
	zhLit46 = "，结束于 "
	zhLit47 = " 至 "
	zhLit48 = "，共 "
	zhLit49 = " 个已结束"
	zhLit50 = "，不足 "
	zhLit51 = " 个）"
	zhLit52 = "%s 在 %s 没有存档收盘价，无法拆分"
	zhLit53 = "%s 没有账本盈亏，无法拆分"
	zhLit54 = "盈亏拆分"
	zhLit55 = "未存储"
	zhLit56 = "输入被拒绝："
	zhLit57 = "没有报价"
	zhLit58 = "按存档的 mid 标记，日期 "
	zhLit59 = "跨日步骤"
	zhLit60 = "买卖价差大"
	zhLit61 = "首个报价较晚"
	zhLit62 = "像是展期"
	zhLit63 = "未拆分："
)
