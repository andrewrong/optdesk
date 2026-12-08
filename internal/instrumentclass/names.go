package instrumentclass

import "strings"

// The words other packages need to name a currency, an IBKR secType, a calendar MIC or the Tokyo exchange without
// spelling the literal themselves. A package that decides a category from them asks Classify instead.
const (
	CurrencyUSD = "USD"
	CurrencyJPY = "JPY"
	CurrencyEUR = "EUR"

	SecTypeStock  = "STK"
	SecTypeOption = "OPT"
	SecTypeIndex  = "IND"
	SecTypeFX     = "CASH"

	CalendarUS = "XNYS"
	CalendarJP = "XTKS"

	ExchangeTokyo = "TSEJ"
	SuffixTokyo   = ".T"
)

// CalendarOfMarket is the MIC of the calendar of a market; "" for a market without one (EU, FX).
func CalendarOfMarket(m Market) string {
	switch m {
	case MarketUS:
		return CalendarUS
	case MarketJP:
		return CalendarJP
	case MarketEU, MarketFX:
		return ""
	}
	return ""
}

// LocalSymbol maps the external symbol of a broker row to the stored one: a name of the Tokyo market loses the
// ".T" exchange suffix once, when text is left; the stock instruments are stored under the bare code. A name of
// another market, or of an instrument that cannot be placed, keeps its text.
func LocalSymbol(in Input, external string) string {
	c, err := Classify(in)
	if err != nil || c.Market != MarketJP {
		return external
	}
	if bare := strings.TrimSuffix(external, SuffixTokyo); bare != "" {
		return bare
	}
	return external
}

// vendorSuffixes are the exchange suffixes a vendor appends to a ticker.
var vendorSuffixes = []string{SuffixTokyo, ".HK", ".SZ", ".SS"}

// CutVendorSuffix removes one vendor exchange suffix (.T, .HK, .SZ, .SS) from an upper-case ticker.
func CutVendorSuffix(ticker string) (string, bool) {
	for _, s := range vendorSuffixes {
		if before, ok := strings.CutSuffix(ticker, s); ok {
			return before, true
		}
	}
	return ticker, false
}
