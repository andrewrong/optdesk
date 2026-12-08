package computefigures

import "github.com/andrewrong/optdesk/internal/instrumentclass"

// usCalendar is the session calendar instrumentclass gives the US stock market.
func usCalendar() string {
	c, _ := instrumentclass.Classify(instrumentclass.Input{Kind: string(instrumentclass.KindStock), Currency: "USD"})
	return c.Calendar
}
