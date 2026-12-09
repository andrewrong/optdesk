package option_candidates_page

import "context"

// ScanProgressRead is what the scan-progress reader returns for one market (R-optdesk-202): the contracts of today's
// open plan, how many of them have a stored open row, and whether a capture batch of the market is still running.
// Market is "us" or "jp".
type ScanProgressRead struct {
	Market   string
	Planned  int
	Captured int
	Running  bool
}

// ScanProgress is the progress bar of the open scan of one market. State is scanning while a batch runs, else ended;
// Missing is the planned contracts not captured, set when ended.
type ScanProgress struct {
	Market   string `json:"market"`
	Planned  int    `json:"planned"`
	Captured int    `json:"captured"`
	Percent  int    `json:"percent"`
	State    string `json:"state"`
	Missing  int    `json:"missing"`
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
		out = append(out, e)
	}
	return out
}
