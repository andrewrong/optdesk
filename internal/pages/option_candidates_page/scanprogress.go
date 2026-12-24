package option_candidates_page

import (
	"context"
	"time"
)

// ScanProgressRead is what the scan-progress reader returns for one market (R-optdesk-202): the contracts of today's
// open plan, how many of them have a stored open row, and whether a capture batch of the market is still running.
// Market is "us" or "jp".
type ScanProgressRead struct {
	Market   string
	Planned  int
	Captured int
	Usable   int // planned contracts whose open row has a usable quote
	Running  bool
	// First and Last are the first and last received_at of the stored rows of the plan; zero without a row.
	First, Last time.Time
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
	// FirstAt and LastAt are the first and last stored open row of the day in the page zone, TimeText their span in
	// the page zone and the exchange zone; all absent while nothing is stored.
	FirstAt  string `json:"first_at,omitempty"`
	LastAt   string `json:"last_at,omitempty"`
	TimeText string `json:"time_text,omitempty"`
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
		e.setTimes(c.Zone, r)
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

// setTimes writes the span of the stored rows of the market; a read without rows leaves it out.
func (e *ScanProgress) setTimes(zone *time.Location, r ScanProgressRead) {
	if r.First.IsZero() || r.Last.IsZero() {
		return
	}
	first, last := r.First.In(zone), r.Last.In(zone)
	e.FirstAt, e.LastAt = first.Format(spotTimeLayout), last.Format(spotTimeLayout)
	span := func(a, b time.Time) string { return a.Format(clockLayout) + zhQuoteTo + b.Format(clockLayout) }
	e.TimeText = first.Format(monthDayLayout) + " " + span(first, last)
	cur := ""
	if r.Market == "jp" {
		cur = currencyJPY
	}
	name, city := exchangeOf(cur)
	if loc, err := time.LoadLocation(name); err == nil {
		e.TimeText += zhQuoteOpenParen + city + " " + span(r.First.In(loc), r.Last.In(loc)) + zhQuoteCloseParen
	}
}
