package optionnotice

import "github.com/andrewrong/optdesk/internal/compute"

// ruleVersion is reported in every result; bump it when a code, severity or threshold rule changes.
const ruleVersion = 3

// DefaultParams implements compute.DefaultNoticeParamsFunc with the thresholds the owner
// confirmed on 2026-11-09: expiry near within 5 calendar days, cushion warn 0.15, act 0.05;
// margin usage warn 0.50, act 0.70, idle 0.10 (owner, 2026-12-16).
func DefaultParams() compute.NoticeParams {
	return compute.NoticeParams{ExpiryDays: 5, CushionWarn: "0.15", CushionAct: "0.05",
		UsageWarn: "0.50", UsageAct: "0.70", UsageIdle: "0.10"}
}

var _ compute.DefaultNoticeParamsFunc = DefaultParams
var _ compute.NewOptionNoticesFunc = New
