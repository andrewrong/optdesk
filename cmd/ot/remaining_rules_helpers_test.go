package main

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// remainingRuleJobs builds the jobs of the ten packages with every instance (buildRemainingRuleJobs).
func remainingRuleJobs(t *testing.T) map[string]contracts.Job {
	t.Helper()
	js, err := buildRemainingRuleJobs()
	if err != nil {
		t.Fatal(err)
	}
	return js
}
