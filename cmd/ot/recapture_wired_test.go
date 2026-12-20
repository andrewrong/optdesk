package main

import (
	"context"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/optioncandidates"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
)

// wiredInner is the inner job of option_candidates the factory builds: it logs its Recompute.
type wiredInner struct {
	log *jcLog
}

func (wiredInner) ID() string { return jobOptionCandidates }
func (wiredInner) Plan(context.Context, contracts.Day) ([]contracts.ExpectedKey, string, error) {
	return jcKey, "h", nil
}
func (wiredInner) Run(context.Context, contracts.Day, []contracts.ExpectedKey) contracts.JobResult {
	return contracts.JobResult{}
}
func (w wiredInner) Recompute(ctx context.Context, day contracts.Day, fresh []string,
	prev func(context.Context, contracts.Day) ([]store.Candidate, error)) contracts.JobResult {
	rows, _ := prev(ctx, day)
	w.log.add("recompute:wired:%v:prev=%d", fresh, len(rows))
	return contracts.JobResult{Returned: 5, Usable: 4}
}

// wiredUS puts the option_candidates the factory builds on the host in place of the stub of the rig.
func wiredUS(t *testing.T, advance time.Duration) *rcRig {
	t.Helper()
	r := newRCRig(t, "option_open", "option_candidates", usSession(), true)
	r.fc.Advance(advance)
	d := newDeps()
	d.newOptionCandidates = func(optioncandidates.CandidateStores, compute.OptionCandidates, []jobs.WatchEntry, clock.Clock) (contracts.Job, error) {
		return wiredInner{log: r.log}, nil
	}
	d.newCandidateRule = func() compute.OptionCandidates { return nil }
	f := jobFactory{d: d, clk: r.fc}.withList(oneUSRow())
	j, err := f.optionCandidates()
	if err != nil {
		t.Fatal(err)
	}
	r.host.set([]contracts.Job{r.pull, j}, r.bf)
	r.add(1, "option_recapture", jcDay, false).Request.Scope = "S1"
	return r
}

// covers: A1
func TestRecaptureRunsWiredCandidatesUS(t *testing.T) {
	t.Parallel()
	r := wiredUS(t, 0)
	r.turn(jcNever)
	f := r.wantEnd(jobrequest.StateDone, reasonCompleted)
	if got := r.calls("recapture:"); len(got) != 1 {
		t.Errorf("recapture calls %v", got)
	}
	if got := r.calls("recompute:"); len(got) != 1 || got[0] != "recompute:wired:[S1]:prev=2" {
		t.Errorf("recompute calls %v", got)
	}
	if len(f.lines) != 2 {
		t.Errorf("lines %+v", f.lines)
	}
}

// covers: A3
func TestRecaptureWiredClosedMarket(t *testing.T) {
	t.Parallel()
	r := wiredUS(t, 7*time.Hour)
	r.turn(jcNever)
	r.wantEnd(jobrequest.StateRefused, reasonMarketClosed)
	if n := len(r.calls("recapture:")) + len(r.calls("recompute:")); n != 0 {
		t.Errorf("a refused request ran %v", r.log.items)
	}
}

// covers: A2
func TestRecaptureRunsWiredCandidatesJP(t *testing.T) {
	t.Parallel()
	sess := clock.Session{IsSession: true, OpenAt: time.Date(2026, 11, 12, 0, 0, 0, 0, time.UTC), CloseAt: time.Date(2026, 11, 12, 6, 30, 0, 0, time.UTC)}
	r := newRCRig(t, "option_open_jp", "option_candidates_jp", sess, true)
	r.fc.Advance(-14 * time.Hour) // 10:00 in Tokyo, in the morning session
	a, logs := testApp(t, "OT_PG_DSN_PAGES=pages-dsn\n")
	f := candidatesFactory(newChainStore(prevDay, "2026-11-28", "2026-12-01", prevDay, recDay), r.fc, false)
	a.candidateDelta(t.Context(), &f, &closerSet{})
	f.d.newCurrencyRule = newDeps().newCurrencyRule
	jp, _, err := buildCandidatesJP(a, &jobCtx{f: &f, extra: &closerSet{}})
	if err != nil || jp == nil {
		t.Fatalf("build JP: %v %v\n%s", jp, err, logs)
	}
	r.host.set([]contracts.Job{r.pull, jp}, r.bf)
	r.add(1, "option_recapture_jp", jcDay, false).Request.Scope = "S1"
	r.turn(jcNever)
	fin := r.q.finishes[len(r.q.finishes)-1]
	if fin.reason == reasonNotRunnable || len(fin.lines) != 2 {
		t.Fatalf("ended %s/%s with lines %+v, want the pull and the recompute to run", fin.state, fin.reason, fin.lines)
	}
}
