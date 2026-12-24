package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/coverage"
)

const cuReading = "readings.reading"

// cuJob is a job that plans the same keys on every day.
type cuJob struct {
	id   string
	keys []contracts.ExpectedKey
	err  error
}

func (j cuJob) ID() string { return j.id }
func (j cuJob) Plan(context.Context, contracts.Day) ([]contracts.ExpectedKey, string, error) {
	return j.keys, "h", j.err
}
func (j cuJob) Run(context.Context, contracts.Day, []contracts.ExpectedKey) contracts.JobResult {
	return contracts.JobResult{}
}

func cuKey(subject string) contracts.ExpectedKey {
	return contracts.ExpectedKey{DatasetID: cuReading, SubjectKey: subject}
}

// cuOwnerRig is a catch-up rig whose readings.reading cells are all missing and whose ledger holds the keys of the days.
func cuOwnerRig(t *testing.T, led store.OpsLedger, expected []contracts.ExpectedKey, js ...contracts.Job) *cuRig {
	t.Helper()
	cov := cuCoverage{days: cuDays, gap: map[string]coverage.State{cuReading: coverage.StateMissing}}
	r := newCURig(t, cov)
	for _, d := range cuDays {
		if err := led.PutExpected(t.Context(), d, "h", expected); err != nil {
			t.Fatal(err)
		}
	}
	r.host.ledger = led
	r.host.set(js, nil)
	return r
}

func markAll(t *testing.T, l *opsMem, st store.PresentStatus, keys ...contracts.ExpectedKey) {
	t.Helper()
	for _, d := range cuDays {
		for _, k := range keys {
			if err := l.MarkPresent(t.Context(), d, k, st); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func recordRuns(t *testing.T, l *opsMem, run store.Run, keys ...contracts.ExpectedKey) {
	t.Helper()
	for _, d := range cuDays {
		for _, k := range keys {
			run.ID, run.Day, run.Key = string(d)+k.SubjectKey, d, k
			if err := l.RecordRun(t.Context(), run); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestCatchUpSkipsDayWithOnlyRetiredKeys(t *testing.T) {
	t.Parallel()
	// covers: A1
	aapl, retired := cuKey("AAPL"), cuKey("retired_metric")
	led := newOpsMem("")
	markAll(t, led, store.StatusPresent, aapl)
	r := cuOwnerRig(t, led, []contracts.ExpectedKey{aapl, retired},
		cuJob{id: "compute_figures", keys: []contracts.ExpectedKey{aapl}},
		cuJob{id: "compute_figures_jp", keys: []contracts.ExpectedKey{cuKey("2406")}})
	markAll(t, led, store.StatusPresent, cuKey("2406"))
	r.host.catchUpPass(t.Context())
	if got := r.enqueuedOf("compute_figures"); len(got) != 0 {
		t.Fatalf("compute_figures enqueued %v, want none", got)
	}
}

func TestCatchUpRequestsOwningMarketInstance(t *testing.T) {
	t.Parallel()
	// covers: A2
	aapl, jp := cuKey("AAPL"), cuKey("2406")
	led := newOpsMem("")
	markAll(t, led, store.StatusPresent, aapl)
	r := cuOwnerRig(t, led, []contracts.ExpectedKey{aapl, jp},
		cuJob{id: "compute_figures", keys: []contracts.ExpectedKey{aapl}},
		cuJob{id: "compute_figures_jp", keys: []contracts.ExpectedKey{jp}})
	r.host.catchUpPass(t.Context())
	if got := r.enqueuedOf("compute_figures"); len(got) != 0 {
		t.Fatalf("compute_figures enqueued %v, want none", got)
	}
	got := r.enqueuedOf("compute_figures_jp")
	for _, d := range []string{"2026-11-04", "2026-11-05"} { // derived data: only the recent trading days
		if !slices.Contains(got, d) {
			t.Fatalf("compute_figures_jp enqueued %v, want %s among them", got, d)
		}
	}
}

func TestCatchUpStillRequestsOwnedOpenKey(t *testing.T) {
	t.Parallel()
	aapl := cuKey("AAPL")
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, l *opsMem)
	}{
		{"missing", func(*testing.T, *opsMem) {}},
		{"expired", func(t *testing.T, l *opsMem) {
			markAll(t, l, store.StatusNoValue, aapl)
			recordRuns(t, l, store.Run{Status: store.RunDone, ErrorCode: "retryable"}, aapl)
		}},
		{"partial", func(t *testing.T, l *opsMem) {
			markAll(t, l, store.StatusNoValue, aapl)
			recordRuns(t, l, store.Run{Status: store.RunDone, ReasonCode: "partial"}, aapl)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			led := newOpsMem("")
			tc.setup(t, led)
			r := cuOwnerRig(t, led, []contracts.ExpectedKey{aapl},
				cuJob{id: "compute_figures", keys: []contracts.ExpectedKey{aapl}})
			r.host.catchUpPass(t.Context())
			want := []string{"2026-11-04", "2026-11-05"} // derived data: only the recent trading days
			if got := r.enqueuedOf("compute_figures"); !slices.Equal(got, want) {
				t.Fatalf("compute_figures enqueued %v, want %v", got, want)
			}
		})
	}
}

func TestCatchUpIgnoresCleanNoValueKeys(t *testing.T) {
	t.Parallel()
	// covers: A4
	aapl, val := cuKey("AAPL"), cuKey("valuation.x")
	led := newOpsMem("")
	markAll(t, led, store.StatusPresent, aapl)
	markAll(t, led, store.StatusNoValue, val)
	recordRuns(t, led, store.Run{Status: store.RunDone}, val)
	r := cuOwnerRig(t, led, []contracts.ExpectedKey{aapl, val},
		cuJob{id: "compute_figures", keys: []contracts.ExpectedKey{aapl, val}})
	r.host.catchUpPass(t.Context())
	if got := r.enqueuedOf("compute_figures"); len(got) != 0 {
		t.Fatalf("compute_figures enqueued %v, want none", got)
	}
}

type failingLedger struct {
	*opsMem
}

func (failingLedger) Expected(context.Context, contracts.Day) ([]contracts.ExpectedKey, string, error) {
	return nil, "", errors.New("ledger down")
}

func TestCatchUpQueuesWhenOwnershipUnknown(t *testing.T) {
	t.Parallel()
	// covers: A5
	aapl := cuKey("AAPL")
	for _, tc := range []struct {
		name string
		led  func() store.OpsLedger
		job  cuJob
	}{
		{"ledger fails", func() store.OpsLedger { return failingLedger{newOpsMem("")} },
			cuJob{id: "compute_figures", keys: []contracts.ExpectedKey{aapl}}},
		{"plan fails", func() store.OpsLedger { l := newOpsMem(""); markAll(t, l, store.StatusPresent, aapl); return l },
			cuJob{id: "compute_figures", err: errors.New("plan down")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := cuOwnerRig(t, tc.led(), []contracts.ExpectedKey{aapl}, tc.job)
			r.host.catchUpPass(t.Context())
			want := []string{"2026-11-04", "2026-11-05"} // derived data: only the recent trading days
			if got := r.enqueuedOf("compute_figures"); !slices.Equal(got, want) {
				t.Fatalf("compute_figures enqueued %v, want %v", got, want)
			}
			if !strings.Contains(r.out.String(), "level=WARN") || !strings.Contains(r.out.String(), "compute_figures") {
				t.Fatalf("no warning naming the job in %q", r.out.String())
			}
		})
	}
}
