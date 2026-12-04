package datacheck

import (
	"context"

	"github.com/andrewrong/optdesk/internal/store/finding"
)

// datasetVolPrefix starts the dataset of a finding; the announcement shows the dataset and never the subject, so the
// index name is part of it.
const datasetVolPrefix = "vol."

// ruleVolDivergence: a day of the check window on which the FRED and the IBKR value of a volatility index both
// exist and differ by more than 0.5%; the evidence is the difference in basis points.
func ruleVolDivergence(ctx context.Context, in Input) ([]finding.Finding, error) {
	out := []finding.Finding{}
	from, to, ok := span(in, calUS)
	if !ok {
		return out, nil
	}
	divs, err := in.Probe.VolDivergences(ctx, from, to)
	if err != nil {
		return nil, err
	}
	for _, d := range divs {
		out = append(out, finding.Finding{
			Rule: finding.RuleVolDivergence, Dataset: datasetVolPrefix + d.Metric, Day: d.Day, Subject: d.Metric, Severity: finding.SeverityWarn,
			Evidence: []finding.Count{{Name: "diverged", N: d.BasisPoints}},
		})
	}
	return out, nil
}
