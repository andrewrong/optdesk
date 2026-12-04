package option_boards

import "github.com/andrewrong/optdesk/internal/pages/shared"

// The stored gate statuses.
const (
	gatePass    = "pass"
	gateBlock   = "block"
	gateUnknown = "unknown"
)

// The gates the pages read.
const (
	gateEvents = "events"
	gateQuote  = "quote"
)

// gateStatus is the status of the named gate; ok is false when the row holds no such gate.
func gateStatus(gates []shared.GateResult, name string) (status string, ok bool) {
	for _, g := range gates {
		if g.Gate == name {
			return g.Status, true
		}
	}
	return "", false
}
