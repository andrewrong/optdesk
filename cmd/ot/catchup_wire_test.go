package main

import (
	"bytes"
	"context"
	"log/slog"
	"sync/atomic"
	"testing"

	jobshared "github.com/andrewrong/optdesk/internal/jobs/shared"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// failCal is a calendar whose every read fails with err and counts the reads.
type failCal struct {
	err   error
	calls atomic.Int32
}

func (c *failCal) Session(context.Context, string, contracts.Day) (clock.Session, error) {
	c.calls.Add(1)
	return clock.Session{}, c.err
}

func (c *failCal) NextSession(context.Context, string, contracts.Day) (clock.Session, error) {
	c.calls.Add(1)
	return clock.Session{}, c.err
}

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)) }

func TestDatasetContractsIncludeAllDatasets(t *testing.T) {
	t.Parallel()
	// covers: A1
	cs := datasetContracts(context.Background(), quietLog(), jobshared.UnionCalendar(cgSessions{}), nil)
	got := map[string]bool{}
	for _, c := range cs {
		got[c.Dataset] = true
	}
	for _, want := range []string{"obs.price_bar", "obs.fx_rate", "account.capture", "obs.series_point"} {
		if !got[want] {
			t.Errorf("dataset %q has no contract; got %v", want, got)
		}
	}
}
