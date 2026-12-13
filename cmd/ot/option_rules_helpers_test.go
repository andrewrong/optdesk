package main

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// optionRuleJobs builds every option job of the five packages (buildOptionRuleJobs).
func optionRuleJobs(t *testing.T) map[string]contracts.Job {
	t.Helper()
	js, err := buildOptionRuleJobs()
	if err != nil {
		t.Fatal(err)
	}
	return js
}
