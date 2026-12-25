package main

import (
	"errors"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// A run the work ledger holds back waits for the source: it says so as a missing input, so the runner sets no retry.
func TestBlockedRunWaitsAsMissingInput(t *testing.T) {
	t.Parallel()
	// covers: A1
	const day = contracts.Day("2026-12-17")
	cases := []struct {
		name    string
		set     workSet
		view    *subjectView
		covered []contracts.Day
	}{
		{"an open day", workSet{job: jobFredSeries}, &subjectView{}, []contracts.Day{day}},
		{"an open history pull", workSet{job: "bars_refresh"}, &subjectView{pulls: make([]workitem.Verdict, 1)}, nil},
		{"no stored history", workSet{job: "bars_refresh", history: true}, &subjectView{}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			res := blockedResult(c.set, true, c.view, c.covered, day)
			var waits contracts.MissingInputError
			if !errors.As(res.Err, &waits) || !waits.MissingInput() || waits.Kind() != contracts.Retryable {
				t.Fatalf("blocked result = %v, want a retryable missing input", res.Err)
			}
		})
	}
}
