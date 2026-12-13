package main

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
)

// marketRuleJobs builds the instance of every market of the ten per-market jobs (buildMarketRuleJobs).
func marketRuleJobs(t *testing.T) []contracts.Job { return marketRuleJobsWith(t, nil) }

// marketRuleJobsWith is marketRuleJobs with every market passed through edit first (nil: as declared).
func marketRuleJobsWith(t *testing.T, edit func(*shared.Market)) []contracts.Job {
	t.Helper()
	js, err := buildMarketRuleJobs(edit)
	if err != nil {
		t.Fatal(err)
	}
	return js
}
