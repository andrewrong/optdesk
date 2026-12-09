package reconcile

import (
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// reasonedErr is a job error that names the reason of the run (a duck-typed ReasonCode method).
type reasonedErr struct {
	kind   contracts.ErrorKind
	reason string
}

func (e reasonedErr) Error() string             { return "slot is over" }
func (e reasonedErr) Kind() contracts.ErrorKind { return e.kind }
func (e reasonedErr) ReasonCode() string        { return e.reason }

// covers: A5
func TestRunKeyRecordsReasonOfNoValueError(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		err  contracts.TypedError
		want string
	}{
		{"missed window", reasonedErr{contracts.NoValue, "missed_window"}, "missed_window"},
		{"no reason named", reasonedErr{contracts.NoValue, ""}, ""},
		{"source answered nothing", noValue{}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			clk := clockwork.NewFakeClockAt(utc("2026-11-04T22:00:00Z"))
			led := newLedger()
			job := &fakeJob{keys: []contracts.ExpectedKey{keyA},
				results: map[contracts.ExpectedKey]contracts.JobResult{keyA: {Err: c.err}}}
			run, err := NewKeyRunner(led, nil, clk).RunKey(t.Context(), job, rkDay, keyA, 1, time.Time{}, clk.Now().Add(time.Minute), "")
			if err != nil {
				t.Fatal(err)
			}
			if run.ReasonCode != c.want {
				t.Fatalf("run reason = %q, want %q", run.ReasonCode, c.want)
			}
			if got := led.present[rkDay][keyA]; got != store.StatusNoValue {
				t.Fatalf("mark = %q, want no_value", got)
			}
		})
	}
}
