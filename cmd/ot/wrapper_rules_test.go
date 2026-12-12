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

func (rulesInner) Repeat() (time.Duration, time.Duration) { return 5 * time.Minute, 2 * time.Hour }
func (rulesInner) Window() (string, time.Duration, time.Duration) {
	return "XNYS", time.Minute, 90 * time.Minute
}
func (rulesInner) After() []string { return []string{"option_open"} }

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
