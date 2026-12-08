package statementcapture

import "github.com/andrewrong/optdesk/internal/instrumentclass"

// usCalendar is the session calendar instrumentclass gives the US stock market, the market of the statement.
func usCalendar() string {
	c, _ := instrumentclass.Classify(instrumentclass.Input{Kind: string(instrumentclass.KindStock), Currency: "USD"})
	return c.Calendar
}
