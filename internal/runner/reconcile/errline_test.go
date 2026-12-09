package reconcile

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/contracts"
)

func TestFailedRunKeepsFirstErrorLine(t *testing.T) {
	// covers: A1
	t.Parallel()
	for _, tc := range []struct{ name, msg, want string }{
		{"first line only", "symbol \"USD.JPY\" of a JPY instrument has a dot\nstack: a.go:1", "symbol \"USD.JPY\" of a JPY instrument has a dot"},
		{"secret removed", "dial postgres://" + "u:pw@db/x token=abc failed\nmore", "dial [redacted] token=[redacted] failed"},
		{"local path removed", "open /srv/app/data/x.csv: no such file\nmore", "open [path]: no such file"},
		{"cut at 200", strings.Repeat("x", 300), strings.Repeat("x", 200)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			clk := clockwork.NewFakeClockAt(utc("2026-11-04T22:00:00Z"))
			k, _ := newLogRunner(clk)
			job := &advJob{fakeJob: &fakeJob{id: "j1"}, clk: clk, res: contracts.JobResult{Err: logErr{msg: tc.msg}}}
			rec, err := k.RunKey(context.Background(), job, rkDay, keyA, 1, time.Time{}, time.Time{}, "")
			if err != nil {
				t.Fatal(err)
			}
			if rec.ErrorLine != tc.want {
				t.Fatalf("error line %q, want %q", rec.ErrorLine, tc.want)
			}
		})
	}
}

func TestOkRunHasNoErrorLine(t *testing.T) {
	t.Parallel()
	clk := clockwork.NewFakeClockAt(utc("2026-11-04T22:00:00Z"))
	k, _ := newLogRunner(clk)
	job := &advJob{fakeJob: &fakeJob{id: "j1"}, clk: clk, res: contracts.JobResult{Returned: 1, Usable: 1}}
	rec, err := k.RunKey(context.Background(), job, rkDay, keyA, 1, time.Time{}, time.Time{}, "")
	if err != nil {
		t.Fatal(err)
	}
	if rec.ErrorLine != "" {
		t.Fatalf("error line %q on an ok run", rec.ErrorLine)
	}
}
