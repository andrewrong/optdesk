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
