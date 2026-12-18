package positions_page

var (
	stockHeads = []string{
		"code:" + headCode,
		"name:" + headName,
		"role:" + headOwner,
		"quantity:" + headQuantity,
		"cost:" + headCost,
		"price:" + headPrice,
		"day:" + headDay,
		"unrealised:" + headUnrealised,
	}
	optionHeads = []string{"code:" + headCode, "name:" + headName, "expiry:" + headExpiry, "days_left:" + headDaysLeft, "role:" + headOwner,
		"quantity:" + headQuantity, "cost:" + headCost, "price:" + headPrice, "day:" + headDay, "unrealised:" + headUnrealised, "open_premium:" + headOpenPremium}
	tradeHeads = []string{"time:" + headTime, "account:" + headAccount, "action:" + headAction, "instrument:" + headInstrument,
		"quantity:" + headQuantity, "price:" + headTradePrice}
)

// rightAligned are the columns of numbers.
var rightAligned = map[string]bool{"quantity": true, "cost": true, "price": true, "day": true, "unrealised": true, "days_left": true, "open_premium": true}

// gapTexts are the words of each gap reason a line of pagefig can carry.
var gapTexts = map[string]string{
	"missing_quote":        textNoMark,
	"missing_input":        textBadNumber,
	"unsupported_currency": textCurrency,
	"no_data":              "No data: no data yet",
	"no_reader":            textNoReader,
	"stale_input":          textStale,
}

func gapText(reason string) string {
	if t, ok := gapTexts[reason]; ok {
		return t
	}
	return "no data yet"
}
