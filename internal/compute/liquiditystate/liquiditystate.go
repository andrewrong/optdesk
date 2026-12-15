// Package liquiditystate decides the tightness state of money-market funding from funding prices
// (quantities only help). Pure: no I/O, no clock. The thresholds live in rules.json under a
// rule_version; they are trial values to be replaced by the offline calibration, without a code change.
package liquiditystate

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"time"

	api "github.com/andrewrong/optdesk/internal/compute/liquiditystateapi"
)

const dayLayout = "2006-01-02"

//go:embed rules.json
var defaultRulesJSON []byte

// Rules is the parsed rule table.
type Rules struct {
	RuleVersion       string  `json:"rule_version"`
	StaleBusinessDays int     `json:"stale_business_days"`
	SpreadBP          float64 `json:"spread_bp"`
	Window            int     `json:"window"`
	MinDays           int     `json:"min_days"`
	TightSpreadBP     float64 `json:"tight_spread_bp"`
	TightRun          int     `json:"tight_run"`
	SRFUSD            float64 `json:"srf_usd"`
	SRFUsedUSD        float64 `json:"srf_used_usd"`
	AmpleRRPUSD       float64 `json:"ample_rrp_usd"`
	AmpleDays         int     `json:"ample_days"`
	RevertDays        int     `json:"revert_days"`
	BaselineDays      int     `json:"baseline_days"`
	BaselineMarginBP  float64 `json:"baseline_margin_bp"`
	// BaselineValidDays is how many non-calendar business days after the end of the baseline's
	// measuring window the comparison still counts.
	BaselineValidDays int `json:"baseline_valid_days"`
}

// Default returns the rules of the embedded rules.json.
func Default() (Rules, error) { return Parse(defaultRulesJSON) }

// Parse reads a rule table.
func Parse(b []byte) (Rules, error) {
	var r Rules
	if err := json.Unmarshal(b, &r); err != nil {
		return Rules{}, fmt.Errorf("parse liquidity state rules: %w", err)
	}
	if r.RuleVersion == "" || r.StaleBusinessDays < 1 || r.Window < 1 || r.MinDays < 1 || r.TightRun < 1 ||
		r.AmpleDays < 1 || r.RevertDays < 1 || r.BaselineDays < 1 ||
		r.BaselineValidDays < 1 || r.SRFUsedUSD < 0 {
		return Rules{}, fmt.Errorf("liquidity state rules: rule_version or a count is invalid")
	}
	return r, nil
}

// Evaluate computes the state under the embedded rules.
func Evaluate(in api.Input) (api.Result, error) {
	r, err := Default()
	if err != nil {
		return api.Result{}, err
	}
	return EvaluateWith(r, in)
}

// EvaluateWith computes the state under r.
func EvaluateWith(r Rules, in api.Input) (api.Result, error) {
	if _, err := time.Parse(dayLayout, string(in.Day)); err != nil {
		return api.Result{}, fmt.Errorf("liquidity state day %q: %w", in.Day, err)
	}
	res := api.Result{RuleVersion: r.RuleVersion}
	if gaps := inputGaps(r, in); len(gaps) > 0 {
		res.State, res.Gaps = api.Unavailable, gaps
		return res, nil
	}
	rows, err := buildRows(in, byDay(in))
	if err != nil {
		return api.Result{}, err
	}
	window := lastNonCalendar(rows, r.Window)
	if len(window) == 0 {
		res.State, res.Gaps = api.Unavailable, []api.Gap{{Series: api.SpreadName, Why: "missing"}}
		return res, nil
	}
	res.Evidence = append(res.Evidence, seasonalEvidence(r, rows, window)...)
	res.State = decide(r, in, rows, window, &res)
	return res, nil
}

// decide evaluates every rule, appends the evidence to res and returns the state: tight when a
// tight rule fires, else somewhat tight, else ample when its three conditions hold, else normal.
func decide(r Rules, in api.Input, rows, window []row, res *api.Result) api.State {
	tight, usage := levelRules(r, in, window[len(window)-1])
	run, runFired := spreadRun(r, window)
	above, aboveFired := spreadAbove(r, window)
	res.Evidence = append(res.Evidence, tight...)
	res.Evidence = append(res.Evidence, run...)
	res.Evidence = append(res.Evidence, above...)
	res.Evidence = append(res.Evidence, usage)
	cal, calFired := srfCalendarAbove(r, in, rows)
	if cal != nil {
		res.Evidence = append(res.Evidence, *cal)
	}
	base, baseOK := baselineAfterQuarterEnd(r, rows)
	if baseOK {
		res.Evidence = append(res.Evidence, base)
	}
	amp, ampFired := ample(r, in, rows)
	res.Evidence = append(res.Evidence, amp...)
	anyTight := runFired
	for _, e := range tight {
		anyTight = anyTight || e.Fired
	}
	switch {
	case anyTight:
		return api.Tight
	case aboveFired || calFired || usage.Fired || (baseOK && base.Fired):
		return api.SomewhatTight
	case ampFired:
		return api.Ample
	}
	return api.Normal
}
