package option_tracking_page

// Chinese explanation texts of the page (owner ask optdesk-4802): string
// constants only; labels and numbers stay English, option terms stay English.
const (
	markOnlyZh = "只有账户标记价，没有该合约的存档行情（无正股收盘价、Delta、IV）"

	flexNoteZh    = "券商对账单次日才到；今天新开或被指派的仓位可能还没显示，见核对表"
	markNoteZh    = "中间价（mid）是收盘买价（bid）与卖价（ask）的中间，不是成交价"
	leftOutTailZh = " 条买入腿未列出，见“持有期权 > 结构”"
	staleTextZh   = "部分未平仓合约没有最新收盘价，相关单元格显示为空缺"

	badgeItmZh = "价内"
	badgeOtmZh = "价外"
	badgeAtmZh = "平值"

	moneynessHintZh  = "占收盘价的百分比，正数表示价外"
	coverageHintZh   = "从开仓日与该合约首条存档行情日两者中较晚的一天起，统计存有双边报价（bid 与 ask 都大于零）的交易日"
	netPremiumHintZh = "开仓交易与平仓交易的现金合计，未扣佣金；买回价高于卖出价时为负"

	coverageNoteHeadZh = "自首条存档行情起，共 "
	coverageNoteMidZh  = " 个仓位日，其中 "
	coverageNoteTailZh = " 个没有双边报价"

	pageTitleZh   = "我的卖出期权跟踪"
	accountZh     = "账户"
	notApplyZh    = "不适用"
	inLifeZh      = "期内"
	earlyZh       = "提前"
	basisZh       = "依据"
	blockedZh     = "阻止"
	unconfirmedZh = "未确认"
	okZh          = "正常"

	noOpenZh     = "没有未平仓的卖出期权"
	noMarkZh     = "没有最新收盘价"
	noEventRowZh = "近 7 天候选表中没有该公司的记录，财报日和除息日未知"
	noGuardRowZh = "没有持仓 call 的保护行，不按安全处理"
	noFlexRowsZh = "该账户没有券商对账单记录"
	noAccountZh  = "没有账户持仓记录，核对表未生成"
	noValueZh    = "没有该数值"
	noCloseZh    = "没有正股收盘价"
	noReaderZh   = "没有读取器"
	unreadableZh = "无法读取该数值"

	noSessionsZh   = "没有交易日读取器，页面无法判断交易日"
	noEodReaderZh  = "没有日终价读取器，财报日和除息日未知"
	noCandidatesZh = "没有候选读取器，财报日和除息日未知"
	noNamesZh      = "没有标的读取器，财报日和除息日未知"

	earlyAssignZh   = "除息日前有提前被指派的风险"
	noDividendZh    = "没有股息信息"
	staleDividendZh = "股息信息已过期"

	notInFlexZh    = "账户里有持仓而券商对账单里没有：可能今天新开，券商对账单 次日才到"
	notInAccountZh = "券商对账单 里是未平仓而账户里已没有：可能今天被指派或到期，券商对账单 还没到"
)

// Texts that were written inside the code of the page.
const (
	zhLit01 = "报价覆盖"
	zhLit02 = "只有单边报价"
	zhLit03 = "没有存档报价"
	zhLit04 = "："
	zhLit05 = "收盘"
	zhLit06 = "最近成交"
	zhLit07 = "未平仓"
	zhLit08 = "已平仓"
	zhLit09 = "被指派"
	zhLit10 = "已到期"
	zhLit11 = "公司"
	zhLit12 = "合约"
	zhLit13 = "开仓日"
	zhLit14 = "数量"
	zhLit15 = "价内外"
	zhLit16 = "正股收盘价"
	zhLit17 = "中间价（mid）"
	zhLit18 = "已收权利金"
	zhLit19 = "留存"
	zhLit20 = "留存比例"
	zhLit21 = "下次财报"
	zhLit22 = "除息日"
	zhLit23 = "提前被指派"
	zhLit24 = "状态"
	zhLit25 = "平仓日"
	zhLit26 = "净权利金"
	zhLit27 = "佣金"
	zhLit28 = "已实现盈亏"
	zhLit29 = "差异"
	zhLit30 = "备注"
)
