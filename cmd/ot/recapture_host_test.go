package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
)

// rcCalendar answers one session for every calendar and day.
type rcCalendar struct{ s clock.Session }

func (c rcCalendar) Session(_ context.Context, id string, day contracts.Day) (clock.Session, error) {
	s := c.s
	s.CalendarID, s.Day = id, day
	return s, nil
}
func (c rcCalendar) NextSession(context.Context, string, contracts.Day) (clock.Session, error) {
	return clock.Session{}, nil
}

// rcPull is the pull job of a market: a job with a plan that can be asked again.
type rcPull struct {
	jcJob
	log   *jcLog
	fresh []string
	res   contracts.JobResult
}

func (p rcPull) Recapture(_ context.Context, _ contracts.Day, symbol string) (contracts.JobResult, []string) {
	p.log.add("recapture:%s:%s", p.id, symbol)
	return p.res, p.fresh
}

// rcCands is the candidate job of a market: it recomputes the symbols it is given.
type rcCands struct {
	jcJob
	log *jcLog
	res contracts.JobResult
}

func (c rcCands) Recompute(ctx context.Context, day contracts.Day, fresh []string,
	prev func(context.Context, contracts.Day) ([]store.Candidate, error)) contracts.JobResult {
	rows, _ := prev(ctx, day)
	c.log.add("recompute:%s:%s:prev=%d", c.id, strings.Join(fresh, ","), len(rows))
	return c.res
}

// rcLocks is a lock set that records the order of the locks taken.
type rcLocks struct{ log *jcLog }

func (l rcLocks) TryLock(job string) (func(), bool) {
	l.log.add("lock:%s", job)
	return func() { l.log.add("unlock:%s", job) }, true
}

type rcRig struct {
	*jcRig
	pull  rcPull
	cands rcCands
}

// newRCRig builds a host with the pull and candidate jobs of a market, a calendar that has the session given and a
// previous run of two rows.
func newRCRig(t *testing.T, pullID, candID string, sess clock.Session, planned bool) *rcRig {
	t.Helper()
	r := &rcRig{jcRig: newJCRig(t)}
	keys := jcKey
	if !planned {
		keys = nil
	}
	r.pull = rcPull{id: pullID, keys: keys, log: r.log, fresh: []string{"S1"}, res: contracts.JobResult{Returned: 3, Usable: 3}}
	r.cands = rcCands{id: candID, keys: jcKey, log: r.log, res: contracts.JobResult{Returned: 5, Usable: 4}}
	r.host.set([]contracts.Job{r.pull, r.cands}, r.bf)
	giveHostLocks(r.host, rcLocks{r.log})
	r.host.setRecapture(recaptureDeps{cal: rcCalendar{sess}, prev: func(context.Context, recaptureMarket, contracts.Day) ([]store.Candidate, error) {
		return []store.Candidate{{InstrumentID: 1}, {InstrumentID: 2}}, nil
	}})
	return r
}

func usSession() clock.Session {
	return clock.Session{IsSession: true, OpenAt: time.Date(2026, 11, 12, 14, 30, 0, 0, time.UTC), CloseAt: time.Date(2026, 11, 12, 21, 0, 0, 0, time.UTC)}
}

func (r *rcRig) calls(prefix string) []string {
	var out []string
	for _, s := range r.log.items {
		if strings.HasPrefix(s, prefix) {
			out = append(out, s)
		}
	}
	return out
}

// covers: A6
func TestRecaptureRequestRunsPullThenCandidates(t *testing.T) {
	t.Parallel()
	r := newRCRig(t, "option_open", "option_candidates", usSession(), true)
	r.add(1, "option_recapture", jcDay, false).Request.Scope = "S1"
	r.turn(jcNever)
	got := fmt.Sprint(r.calls("lock:"), r.calls("recapture:"), r.calls("recompute:"), r.calls("backfill"))
	want := fmt.Sprint([]string{"lock:option_open", "lock:option_candidates"}, []string{"recapture:option_open:S1"},
		[]string{"recompute:option_candidates:S1:prev=2"}, []string(nil))
	if got != want {
		t.Errorf("calls\n got %s\nwant %s", got, want)
	}
	f := r.wantEnd(jobrequest.StateDone, reasonCompleted)
	if len(f.lines) != 2 || f.lines[0].Dataset != "obs.option_open" || f.lines[1].Dataset != "candidates.option_candidate" ||
		f.lines[0].Usable != 3 || f.lines[1].Returned != 5 {
		t.Errorf("progress lines %+v, want the pull then the candidates", f.lines)
	}
}

// covers: A4
func TestRecaptureRefusedWhenClosedOrNoPlan(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		job, pull string
		cands     string
		sess      clock.Session
		planned   bool
		advance   time.Duration
		reason    string
	}{
		{"holiday", "option_recapture", "option_open", "option_candidates", clock.Session{}, true, 0, "market_closed"},
		{"after the close", "option_recapture", "option_open", "option_candidates", usSession(), true, 7 * time.Hour, "market_closed"},
		{"lunch break", "option_recapture_jp", "option_open_jp", "option_candidates_jp", clock.Session{IsSession: true,
			OpenAt: time.Date(2026, 11, 12, 0, 0, 0, 0, time.UTC), CloseAt: time.Date(2026, 11, 12, 6, 30, 0, 0, time.UTC)}, true, -12 * time.Hour, "market_closed"},
		{"no plan", "option_recapture", "option_open", "option_candidates", usSession(), false, 0, reasonNoPlan},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newRCRig(t, tc.pull, tc.cands, tc.sess, tc.planned)
			r.fc.Advance(tc.advance)
			r.add(1, tc.job, jcDay, false)
			r.turn(jcNever)
			r.wantEnd(jobrequest.StateRefused, tc.reason)
			if n := len(r.calls("recapture:")) + len(r.calls("recompute:")) + len(r.calls("backfill")); n != 0 {
				t.Errorf("a refused request ran %d steps: %v", n, r.log.items)
			}
		})
	}
}
