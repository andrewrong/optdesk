package optionopen

import "github.com/andrewrong/optdesk/internal/instrumentclass"

// secOf is the IBKR secType instrumentclass gives a kind.
func secOf(k instrumentclass.Kind) string {
	s, _ := instrumentclass.SecTypeOfKind(string(k))
	return s
}

// kindOfSec is the kind of a stored IBKR secType; empty for a word instrumentclass does not know.
func kindOfSec(sec string) instrumentclass.Kind {
	k, _ := instrumentclass.KindOfSecType(sec)
	return k
}

// calendarOf is the session calendar instrumentclass gives an instrument of a kind in a currency; empty when the
// class cannot be decided.
func calendarOf(k instrumentclass.Kind, currency string) string {
	c, err := instrumentclass.Classify(instrumentclass.Input{Kind: string(k), Currency: currency})
	if err != nil {
		return ""
	}
	return c.Calendar
}

// QuoteExchange is the exchange to ask an option's quote on: SMART for an option of the US market, whatever
// exchange the stored contract holds (IBUSOPT and ISE rows get no quotes), and the stored exchange for every other
// option. instrumentclass decides what is a US option.
func QuoteExchange(currency, stored string) string {
	c, err := instrumentclass.Classify(instrumentclass.Input{Kind: string(instrumentclass.KindOption), Currency: currency, Exchange: stored})
	if err != nil || c.Market != instrumentclass.MarketUS {
		return stored
	}
	return c.Exchange
}
