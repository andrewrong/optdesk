package datacheck

import (
	"context"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/coverage"
	"github.com/andrewrong/optdesk/internal/store/finding"
)

// allCalendars lists the calendars a dataset outside the expected list may belong to.
var allCalendars = []string{calUS, calJP}

// windowDays returns the set of days a dataset is judged on: the window of its calendar when the dataset
// is in the expected list, else the days of every window.
func windowDays(in Input, dataset string) map[contracts.Day]bool {
	cals, mine := allCalendars, in.ownsUnlisted()
	for _, e := range in.Expected {
		if e.Dataset == dataset {
			cals, mine = []string{e.Calendar}, in.owns(e.Calendar)
			break
		}
	}
	days := map[contracts.Day]bool{}
	if !mine {
		return days
	}
	for _, c := range cals {
		for _, d := range in.Windows[c] {
			days[d] = true
		}
	}
	return days
}

// ruleCaptureGap: a ledger cell of a window day with missing, expired or partial keys (one finding per cell), and one
// finding per key whose collection time had passed when it was asked for (Subject is the slot, the evidence name
// missed_window is the reason). A no_value the source itself answered is not reported.
func ruleCaptureGap(ctx context.Context, in Input) ([]finding.Finding, error) {
	out := []finding.Finding{}
	from, to, ok := span(in, allCalendars...)
	if !ok {
		return out, nil
	}
	cells, err := in.Cov.Cells(ctx, from, to)
	if err != nil {
		return nil, err
	}
	for _, c := range cells {
		if c.Dataset == datasetID || !windowDays(in, c.Dataset)[c.Day] {
			continue
		}
		if c.Missing+c.Expired+c.Partial > 0 {
			out = append(out, gapFinding(c))
		}
		for _, slot := range c.MissedKeys {
			out = append(out, finding.Finding{
				Rule: finding.RuleCaptureGap, Dataset: c.Dataset, Day: c.Day, Subject: slot, Severity: finding.SeverityWarn,
				Evidence: []finding.Count{{Name: "missed_window", N: 1}},
			})
		}
	}
	return out, nil
}

// gapFinding is the finding of one cell; partial is named only when the cell has partial keys.
func gapFinding(c coverage.Cell) finding.Finding {
	ev := []finding.Count{{Name: "keys", N: c.Keys}, {Name: "missing", N: c.Missing}, {Name: "expired", N: c.Expired}}
	if c.Partial > 0 {
		ev = append(ev, finding.Count{Name: "partial", N: c.Partial})
	}
	return finding.Finding{
		Rule: finding.RuleCaptureGap, Dataset: c.Dataset, Day: c.Day, Severity: finding.SeverityWarn, Evidence: ev,
	}
}

// rulePlanAbsent: an expected dataset with no cell on a session day of its calendar's window. A dataset may be
// expected under several calendars; the calendar id is the subject, so each (dataset, calendar, day) is one key.
func rulePlanAbsent(ctx context.Context, in Input) ([]finding.Finding, error) {
	out := []finding.Finding{}
	from, to, ok := span(in, allCalendars...)
	if !ok || len(in.Expected) == 0 {
		return out, nil
	}
	cells, err := in.Cov.Cells(ctx, from, to)
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for _, c := range cells {
		have[c.Dataset+"\x00"+string(c.Day)] = true
	}
	seen := map[ExpectedDataset]bool{}
	for _, e := range in.Expected {
		if e.Dataset == datasetID || seen[e] || !in.owns(e.Calendar) {
			continue
		}
		seen[e] = true
		for _, d := range in.Windows[e.Calendar] {
			if have[e.Dataset+"\x00"+string(d)] {
				continue
			}
			out = append(out, finding.Finding{
				Rule: finding.RulePlanAbsent, Dataset: e.Dataset, Day: d, Subject: e.Calendar, Severity: finding.SeverityWarn,
				Evidence: []finding.Count{{Name: "cells", N: 0}},
			})
		}
	}
	return out, nil
}

// ruleGapUnclosed: an open job gap of a window day first seen more than GapGrace before Now.
func ruleGapUnclosed(ctx context.Context, in Input) ([]finding.Finding, error) {
	out := []finding.Finding{}
	gaps, err := in.Probe.OpenGaps(ctx)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, g := range gaps {
		ds := g.Dataset
		if ds == "" {
			ds = g.JobID
		}
		age := in.Now.Sub(g.FirstSeenAt)
		if age <= GapGrace || !windowDays(in, ds)[g.Day] {
			continue
		}
		// The job id tells apart the gaps of one dataset and day; one finding per job.
		k := ds + "\x00" + string(g.Day) + "\x00" + g.JobID
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, finding.Finding{
			Rule: finding.RuleGapUnclosed, Dataset: ds, Day: g.Day, Subject: g.JobID, Severity: finding.SeverityWarn,
			Evidence: []finding.Count{{Name: "age_hours", N: int(age.Hours())}},
		})
	}
	return out, nil
}
