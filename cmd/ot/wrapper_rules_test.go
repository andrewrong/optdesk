package main

import (
	"bytes"
	"log/slog"
	"reflect"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
)

// rulesInner answers every optional rule method, so that a wrapper that forwards fewer of them is seen.
type rulesInner struct{ *fakeInner }

func (r rulesInner) Rules() runner.JobRules {
	out := r.fakeInner.Rules()
	out.Every, out.Span = 5*time.Minute, 2*time.Hour
	out.Window = &runner.WindowRule{CalendarID: "XNYS", OpenOffset: time.Minute, CloseOffset: 90 * time.Minute}
	out.After = []string{"option_open"}
	return out
}

// covers: A2
func TestWrappersPassJobRulesWhole(t *testing.T) {
	t.Parallel()
	inner := rulesInner{&fakeInner{tag: "x", runs: new([]*fakeInner)}}
	want := runner.RulesOf(inner)
	if !want.Scheduled || want.Every == 0 || want.Window == nil || len(want.After) == 0 || want.RunBound == 0 || !want.RestartSensitive {
		t.Fatalf("the inner job does not answer every rule: %+v", want)
	}

	listed := listedOver(t, func(int) contracts.Job { return inner })
	if got := runner.RulesOf(listed); !reflect.DeepEqual(got, want) {
		t.Errorf("listed job: %+v, want %+v", got, want)
	}

	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	st := &heldFakeStore{}
	held, err := heldRows(inner, st, st, &heldFakeAccount{}, nil, fakeClock{time.Date(2026, 11, 10, 22, 0, 0, 0, time.UTC)},
		slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), "ds", 20, zone)
	if err != nil {
		t.Fatal(err)
	}
	if got := runner.RulesOf(held); !reflect.DeepEqual(got, want) {
		t.Errorf("held rows job: %+v, want %+v", got, want)
	}
}
