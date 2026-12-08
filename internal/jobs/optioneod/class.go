package optioneod

import (
	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
)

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

// calendarOf is the session calendar instrumentclass gives a contract; empty when its class cannot be decided.
func calendarOf(c broker.Contract) string {
	cl, err := instrumentclass.Classify(instrumentclass.Input{Kind: c.SecType, Currency: c.Currency, Exchange: c.Exchange, Symbol: c.Symbol})
	if err != nil {
		return ""
	}
	return cl.Calendar
}
