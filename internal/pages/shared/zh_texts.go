package shared

// The Chinese notes of BarSourceOf, the one door for Chinese text of this package (cmd/ot english_test.go).
const (
	noteYfinance = "日线均为 Yahoo 数据（IB 历史数据暂不可用），当日指标可能基于 Yahoo 价格；IB 历史数据恢复后自动改回 IB 数据"
	noteMixed    = "日线含 Yahoo 数据，当日指标可能基于 Yahoo 价格；IB 历史数据恢复后自动改回 IB 数据"
)

// The notes of YenRate: the rate with its day, and the missing rate.
const (
	yenFXNote   = "汇率 %s %s，%s"
	yenNoFXNote = "没有可用的 USDJPY 汇率：日元金额没有折成美元。"
)

// The line about the legs suspected closed.
const (
	closedNoteFormat    = "疑似已平仓 %d 条，等对账单确认：%s"
	closedNoteSeparator = "、"
)
