package main

import (
	"fmt"
	"slices"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/shared"
)

// requestOnlyJobs are the production jobs that declare no slot because they run only on a request. No production
// job is one today; a job without a slot that is not listed here fails the start, so a job whose job.toml lost its
// calendar is not silently never scheduled.
var requestOnlyJobs = []string{}

// checkJobRules is checkJobRulesAllowing with the requestOnlyJobs list.
func checkJobRules(js []contracts.Job) error { return checkJobRulesAllowing(js, requestOnlyJobs) }

// checkJobRulesAllowing fails when a job of the assembly declares no Rules(), declares no slot and is not in
// requestOnly, or declares a slot without its calendar, anchor or zone. The error names the job id, so a start
// fails before any job runs.
func checkJobRulesAllowing(js []contracts.Job, requestOnly []string) error {
	for _, j := range js {
		r, ok := j.(runner.Ruled)
		if !ok {
			return fmt.Errorf("job %s declares no Rules()", j.ID())
		}
		rules := r.Rules()
		if !rules.Scheduled {
			if !slices.Contains(requestOnly, j.ID()) {
				return fmt.Errorf("job %s declares no slot and is not in the request-only list", j.ID())
			}
			continue
		}
		if rules.Calendar == "" || rules.Anchor == "" || (rules.Anchor == shared.AnchorTime && rules.Zone == "") {
			return fmt.Errorf("job %s has incomplete Rules(): a slot needs calendar and anchor, and a zone for a time anchor", j.ID())
		}
	}
	return nil
}
