package main

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
)

func TestJobRequestMissingInputNotBrokerSilent(t *testing.T) {
	t.Parallel()
	res := jcLines(runner.GroupRan, runner.GroupRan, runner.GroupRan)
	for i := range res.Keys {
		res.Keys[i].ErrorCode = "retryable"
	}
	jcResult(t, res, nil, jobrequest.StateDone, "completed")
}
