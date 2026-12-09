package option_candidates_page

import "context"

// RecaptureState is the state of one manual re-capture request of option data (R-optdesk-184), for the buttons of the
// page. Market is "us" or "jp"; Symbol is empty for the whole market. State is queued, running, done, refused,
// failed or interrupted; KeysDone and KeysTotal count the keys of the request. ReasonCode is the reason code of the
// queue for a refused, failed or interrupted request; the page writes ReasonText, in Chinese, from it.
type RecaptureState struct {
	Market     string  `json:"market"`
	Symbol     string  `json:"symbol"`
	State      string  `json:"state"`
	KeysDone   int     `json:"keys_done"`
	KeysTotal  int     `json:"keys_total"`
	ReasonCode string  `json:"-"`
	ReasonText *string `json:"reason_text,omitempty"`
}

var recaptureReasons = map[string]string{
	"market_closed": zhRecaptureMarketClosed, "no_plan": zhRecaptureNoPlan, "not_today": zhRecaptureNotToday,
	"not_runnable": zhRecaptureNotRunnable, "job_running": zhRecaptureJobRunning, "no_usable_quote": zhRecaptureNoUsable,
	"stopped": zhRecaptureStopped, "error": zhRecaptureError, "plan_failed": zhRecapturePlanFailed,
}

// reasonTextOf is the Chinese text of a reason code; a code with no text of its own gets the default.
func reasonTextOf(code string) string {
	if t, ok := recaptureReasons[code]; ok {
		return t
	}
	return zhRecaptureDefault
}

// recapturesOf reads the states of the re-capture requests; none without a reader. A reader error leaves the page
// without buttons state, like a missing reader.
func recapturesOf(ctx context.Context, c Config) []RecaptureState {
	if c.Recapture == nil {
		return nil
	}
	states := c.Recapture(ctx)
	for i := range states {
		if states[i].ReasonCode != "" {
			t := reasonTextOf(states[i].ReasonCode)
			states[i].ReasonText = &t
		}
	}
	return states
}
