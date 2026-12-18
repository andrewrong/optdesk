package ruleparam

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/andrewrong/optdesk/internal/compute/settingsapi"
)

// ErrUnknownKey is returned for a key that is not in the registry.
var ErrUnknownKey = errors.New("ruleparam: unknown key")

// ErrRefused is returned for a text the kind or the range of its key refuses.
var ErrRefused = errors.New("ruleparam: value refused")

// Kinds of a parameter.
const (
	kindInt     = "int"
	kindDecimal = "decimal"
)

// specs is the one table of the rule parameters. A key is
// <strategy>.<market>.<param>; a default equals the value of the job manifest
// of that market (internal/jobs/optioncandidates job.toml and job_jp.toml;
// put_delta_max is the rule's own 0.3). The DTE bounds are the intersection of
// the option_open and option_eod fetch windows: US 15 to 45, JP 14 to 75.
// Defaults are canonical text. A key is added here, by a reviewed change, never
// by the form.
var specs = []settingsapi.RuleParamSpec{
	{Key: "short_put.us.min_dte", Label: "美股·卖 put 最短到期天数", Unit: "days", Kind: kindInt, Default: "21", Min: "15", Max: "45"},
	{Key: "short_put.us.max_dte", Label: "美股·卖 put 最长到期天数", Unit: "days", Kind: kindInt, Default: "45", Min: "15", Max: "45"},
	{Key: "short_put.us.max_spread", Label: "美股·卖 put 最大买卖价差", Unit: "ratio", Kind: kindDecimal, Default: "0.1", Min: "0.01", Max: "0.3"},
	{Key: "short_put.us.put_delta_max", Label: "美股·卖 put Delta 上限", Unit: "delta", Kind: kindDecimal, Default: "0.3", Min: "0.05", Max: "0.5"},
	{Key: "short_put.jp.min_dte", Label: "日股·卖 put 最短到期天数", Unit: "days", Kind: kindInt, Default: "21", Min: "14", Max: "75"},
	{Key: "short_put.jp.max_dte", Label: "日股·卖 put 最长到期天数", Unit: "days", Kind: kindInt, Default: "60", Min: "14", Max: "75"},
	{Key: "short_put.jp.max_spread", Label: "日股·卖 put 最大买卖价差", Unit: "ratio", Kind: kindDecimal, Default: "0.3", Min: "0.01", Max: "0.3"},
	{Key: "short_put.jp.put_delta_max", Label: "日股·卖 put Delta 上限", Unit: "delta", Kind: kindDecimal, Default: "0.3", Min: "0.05", Max: "0.5"},
}

type registry struct{}

// New builds the registry; it is a settingsapi.NewRuleParamsFunc.
func New() settingsapi.RuleParams { return registry{} }

// Specs returns a copy of the keys in their fixed order.
func (registry) Specs() []settingsapi.RuleParamSpec {
	return append([]settingsapi.RuleParamSpec(nil), specs...)
}

// Resolve gives every key the stored text, or the default when the text is
// missing or empty. Keys outside the table are dropped.
func (registry) Resolve(stored map[string]string) map[string]string {
	out := make(map[string]string, len(specs))
	for _, s := range specs {
		if v := stored[s.Key]; v != "" {
			out[s.Key] = v
		} else {
			out[s.Key] = s.Default
		}
	}
	return out
}

func lookup(key string) (settingsapi.RuleParamSpec, bool) {
	for _, s := range specs {
		if s.Key == key {
			return s, true
		}
	}
	return settingsapi.RuleParamSpec{}, false
}

// jpMinWindow is the least width in days of the JP window: JPX expiries lie up
// to about 35 days apart, so a narrower window can hold none.
const jpMinWindow = 35

// Validate checks the combination rules of every scope over a resolved map:
// min_dte <= max_dte, and for the JP scope max_dte - min_dte >= 35. A scope
// whose texts are not integers is left to Normalize.
func (registry) Validate(resolved map[string]string) error {
	for _, market := range []string{"us", "jp"} {
		minKey := "short_put." + market + ".min_dte"
		maxKey := "short_put." + market + ".max_dte"
		lo, err1 := strconv.Atoi(resolved[minKey])
		hi, err2 := strconv.Atoi(resolved[maxKey])
		if err1 != nil || err2 != nil {
			continue
		}
		if lo > hi {
			return fmt.Errorf("%w: %s（%d）不能大于 %s（%d）", ErrRefused, minKey, lo, maxKey, hi)
		}
		if market == "jp" && hi-lo < jpMinWindow {
			return fmt.Errorf("%w: %s 与 %s 的窗口宽度须至少 %d 天（现为 %d 天）", ErrRefused, maxKey, minKey, jpMinWindow, hi-lo)
		}
	}
	return nil
}
