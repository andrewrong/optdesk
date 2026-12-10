package option_candidates_page

import "context"

// ScanProgressRead is what the scan-progress reader returns for one market (R-optdesk-202): the contracts of today's
// open plan, how many of them have a stored open row, and whether a capture batch of the market is still running.
// Market is "us" or "jp".
type ScanProgressRead struct {
	Market   string
	Planned  int
	Captured int
	Usable   int // planned contracts whose open row has a usable quote
	Running  bool
}

// healthOkPercent is the share (0.80) of planned contracts with a usable quote at which an ended scan is ok.
const healthOkPercent = 80

// ScanProgress is the progress bar of the open scan of one market. State is scanning while a batch runs, else ended;
// Missing is the planned contracts not captured, set when ended.
type ScanProgress struct {
	Market   string `json:"market"`
	Planned  int    `json:"planned"`
	Captured int    `json:"captured"`
	Percent  int    `json:"percent"`
	State    string `json:"state"`
	Missing  int    `json:"missing"`
	// Health is ok or check once the scan has ended; absent while scanning.
	Health string `json:"health,omitempty"`
}

// scanProgressOf turns the reads into entries; a market with no plan has none, and no reader gives none.
func scanProgressOf(ctx context.Context, c Config) []ScanProgress {
	if c.ScanProgress == nil {
		return nil
	}
	var out []ScanProgress
	for _, r := range c.ScanProgress(ctx) {
		if r.Planned <= 0 {
			continue
		}
		e := ScanProgress{Market: r.Market, Planned: r.Planned, Captured: r.Captured, Percent: r.Captured * 100 / r.Planned, State: "ended"}
		if r.Running {
			e.State = "scanning"
		} else if r.Planned > r.Captured {
			e.Missing = r.Planned - r.Captured
		}
		if !r.Running {
			e.Health = healthOf(r)
		}
		out = append(out, e)
	}
	return out
}

// healthOf is ok when the usable share of the plan reaches healthOkPercent, else check.
func healthOf(r ScanProgressRead) string {
	if r.Usable*100 >= healthOkPercent*r.Planned {
		return "ok"
	}
	return "check"
}
