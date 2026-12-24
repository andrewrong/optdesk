package main

import (
	"slices"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/coverage"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
)

// gapsOfJobs marks every dataset of the named jobs missing on every day.
func gapsOfJobs(jobs ...string) map[string]coverage.State {
	gap := map[string]coverage.State{}
	for _, j := range dataHealthJobs() {
		if slices.Contains(jobs, j.ID) {
			for _, ds := range j.Datasets {
				gap[ds] = coverage.StateMissing
			}
		}
	}
	return gap
}

// covers: A2
func TestCatchUpNeverRequestsPastLiveDay(t *testing.T) {
	t.Parallel()
	// quote_snapshot and option_eod give only the present; macro_events keeps only the newest state.
	jobs := []string{"quote_snapshot", "option_eod", "macro_events"}
	r := newCURig(t, cuCoverage{days: cuDays, gap: gapsOfJobs(jobs...)})
	r.clk.Advance(time.Date(2026, 11, 6, 22, 0, 0, 0, time.UTC).Sub(r.clk.Now())) // after the close slots of 11-06
	if _, err := r.host.catchUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, j := range jobs {
		if got := r.enqueuedOf(j); !slices.Equal(got, []string{"2026-11-06"}) {
			t.Errorf("%s enqueued %v, want today only", j, got)
		}
	}
}

// A live gap of today is asked again after a failed request, as long as it is still today in the zone of the job.
func TestLiveDatasetRetriedSameDay(t *testing.T) {
	t.Parallel()
	r := newCURig(t, cuCoverage{days: cuDays, gap: gapsOfJobs("option_eod")})
	r.clk.Advance(time.Date(2026, 11, 6, 22, 0, 0, 0, time.UTC).Sub(r.clk.Now()))
	// the request of yesterday's New York day for today's data does not hold today back.
	r.post.rows = []jobrequest.Row{{ID: 1, State: jobrequest.StateFailed, RequestedAt: r.clk.Now().Add(-24 * time.Hour),
		Request: jobrequest.Request{JobID: "option_eod", Day: "2026-11-06"}}}
	if _, err := r.host.catchUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := r.enqueuedOf("option_eod"); !slices.Equal(got, []string{"2026-11-06"}) {
		t.Fatalf("enqueued %v, want today again", got)
	}
}

// covers: A4
func TestCatchUpDerivedOnlyRecentDays(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		gaps []contracts.Day
		want []string
	}{
		{"all days", cuDays, []string{"2026-11-04", "2026-11-05", "2026-11-06"}},
		{"only older days", []contracts.Day{"2026-11-02", "2026-11-03"}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			only := map[contracts.Day]bool{}
			for _, d := range c.gaps {
				only[d] = true
			}
			r := newCURig(t, cuCoverage{days: cuDays, gap: gapsOfJobs("book_risk"), only: only})
			r.clk.Advance(time.Date(2026, 11, 6, 23, 0, 0, 0, time.UTC).Sub(r.clk.Now()))
			if _, err := r.host.catchUp(t.Context()); err != nil {
				t.Fatal(err)
			}
			if got := r.enqueuedOf("book_risk"); !slices.Equal(got, c.want) {
				t.Errorf("enqueued %v, want %v", got, c.want)
			}
		})
	}
}
