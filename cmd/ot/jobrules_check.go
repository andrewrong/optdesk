package main

import (
	"fmt"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/shared"
)

// checkJobRules fails when a job of the assembly declares no Rules(), or declares a slot without its
// calendar, anchor or zone. The error names the job id, so a start fails before any job runs.
func checkJobRules(js []contracts.Job) error {
	for _, j := range js {
		r, ok := j.(runner.Ruled)
		if !ok {
			return fmt.Errorf("job %s declares no Rules()", j.ID())
		}
		rules := r.Rules()
		if !rules.Scheduled {
			continue
		}
		if rules.Calendar == "" || rules.Anchor == "" || (rules.Anchor == shared.AnchorTime && rules.Zone == "") {
			return fmt.Errorf("job %s has incomplete Rules(): a slot needs calendar and anchor, and a zone for a time anchor", j.ID())
		}
	}
	return nil
}
