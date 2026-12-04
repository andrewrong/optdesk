package shared

import (
	"encoding/json"
	"errors"
	"regexp"
)

var (
	gatePattern = regexp.MustCompile(`^[a-z_]{1,32}$`)
	codePattern = regexp.MustCompile(`^[a-z_]{1,48}$`)
)

// ErrBadGates is the error of ParseGates for a text the pages could not show.
var ErrBadGates = errors.New("pages: unreadable gates")

// GateResult is one stored gate result.
type GateResult struct {
	Gate   string `json:"gate"`
	Status string `json:"status"`
	Reason string `json:"reason"`
}

// ParseGates reads the stored JSON array text of the gate results; a text that is not one, or a result the
// page could not show, is an error (ErrBadGates).
func ParseGates(text string) ([]GateResult, error) {
	var gates []GateResult
	if err := json.Unmarshal([]byte(text), &gates); err != nil || gates == nil {
		return nil, ErrBadGates
	}
	for _, g := range gates {
		if !gatePattern.MatchString(g.Gate) {
			return nil, ErrBadGates
		}
		switch g.Status {
		case "pass":
		case "block", "unknown":
			if !codePattern.MatchString(g.Reason) {
				return nil, ErrBadGates
			}
		default:
			return nil, ErrBadGates
		}
	}
	return gates, nil
}
