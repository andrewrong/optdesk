package option_boards

import (
	"encoding/json"
	"errors"
	"regexp"
)

var (
	gatePattern = regexp.MustCompile(`^[a-z_]{1,32}$`)
	codePattern = regexp.MustCompile(`^[a-z_]{1,48}$`)
)

var errBadGates = errors.New("option_boards: unreadable gates")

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

// gateResult is one stored gate result.
type gateResult struct {
	Gate   string `json:"gate"`
	Status string `json:"status"`
	Reason string `json:"reason"`
}

// parseGates reads the stored JSON array text of the gate results; a text that is not one, or a result the page
// could not show, is an error.
func parseGates(text string) ([]gateResult, error) {
	var gates []gateResult
	if err := json.Unmarshal([]byte(text), &gates); err != nil || gates == nil {
		return nil, errBadGates
	}
	for _, g := range gates {
		if !gatePattern.MatchString(g.Gate) {
			return nil, errBadGates
		}
		switch g.Status {
		case gatePass:
		case gateBlock, gateUnknown:
			if !codePattern.MatchString(g.Reason) {
				return nil, errBadGates
			}
		default:
			return nil, errBadGates
		}
	}
	return gates, nil
}

// gateStatus is the status of the named gate; ok is false when the row holds no such gate.
func gateStatus(gates []gateResult, name string) (status string, ok bool) {
	for _, g := range gates {
		if g.Gate == name {
			return g.Status, true
		}
	}
	return "", false
}
