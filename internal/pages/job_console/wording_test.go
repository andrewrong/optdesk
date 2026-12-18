package job_console

import (
	"context"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/pages/glossary_page"
	"github.com/andrewrong/optdesk/internal/pages/pagestest"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
)

// covers: A1
func TestWordingFollowsGlossaryOther(t *testing.T) {
	t.Parallel()
	docs := map[string][]byte{}
	add := func(name string, rows ...jobrequest.Row) {
		b, err := Build(context.Background(), &fakeReader{recent: rows}, fixedNow, &Form{PostPath: "/jobs", Expires: "1", MAC: "m"}, 0, []JobInfo{{ID: "compute_figures", Kind: "any_day", ForceOK: true}}) //nolint:lll // escaped Chinese literal
		if err != nil {
			t.Fatal(err)
		}
		docs[name] = b
	}
	states := []struct {
		state   jobrequest.State
		reasons []string
	}{
		{jobrequest.StateRunning, []string{""}},
		{jobrequest.StateDone, []string{"completed"}},
		{jobrequest.StateRefused, []string{"no_key", "not_due", "no_plan", "left_out", "not_runnable", "not_today", "job_running"}},
		{jobrequest.StateFailed, []string{"slot_near", "lease_held", "plan_failed", "error", "restart"}},
		{jobrequest.StateInterrupted, []string{"stopped"}},
		{jobrequest.StateWithdrawn, []string{"withdrawn"}},
		{jobrequest.StateQueued, []string{""}},
	}
	for _, s := range states {
		var rows []jobrequest.Row
		for i, reason := range s.reasons {
			r := rowReason(int64(i+1), s.state, reason)
			r.StartedAt = fixedNow.Add(-time.Minute)
			rows = append(rows, r)
		}
		add(string(s.state), rows...)
	}
	due := fixedNow.Add(time.Hour)
	lines := []jobrequest.KeyLine{
		{Group: "already_present", Mark: "present"},
		{Group: "not_due", DueAt: due},
		{Group: "lease_held"},
		{Group: "not_reached", ReasonCode: "slot_near"},
		{Group: "rerun", ErrorCode: "timeout", Mark: "present"},
		{Group: "rerun", ReasonCode: "no_value", Mark: "present"},
		{Group: "rerun", Mark: "present", Returned: 5, Usable: 5},
		{Group: "ran", Status: "abandoned"},
		{Group: "ran", Status: "partial", Returned: 7, Usable: 3},
		{Group: "ran", Status: "done", Mark: "present", Returned: 12, Usable: 12},
		{Group: "ran", Status: "done", Returned: 12, Usable: 12},
		{Group: "ran", Status: "done", ReasonCode: "empty_before_close"},
		{Group: "ran", Status: "done", Mark: "no_value"},
	}
	for i, l := range lines {
		l.Dataset, l.Subject = "figures", "US:AAPL"
		add("line"+string(rune('a'+i)), row(1, jobrequest.StateDone, l))
	}
	for _, p := range pagestest.WordingProblems(pagestest.TermsOf(glossary_page.Terms()), docs, "compute_figures", "AAPL", "UTC", "figures", "US", "timeout") {
		t.Error(p)
	}
}
