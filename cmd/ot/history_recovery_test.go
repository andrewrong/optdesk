package main

import (
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/coverage"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
)

// Design: R-optdesk-178. When the history farm of a gateway is back, the gap days of the three history jobs are
// requested at once, even for a (job, day) already requested today and still inside its catch-up backoff.

func TestHistoryRecoveryEnqueuesGaps(t *testing.T) {
	t.Parallel()
	// covers: A5
	t.Run("contract datasets", func(t *testing.T) {
		t.Parallel()
		r := newCGRig(t, ny(6, 17, 0), barsContract("2026-11-02", "AAPL"), fxContract("2026-11-02"))
		days := slices.DeleteFunc(cgDays("2026-11-02", "2026-11-06"), func(d string) bool { return d == "2026-11-04" })
		r.valid(t, "obs.price_bar", "AAPL", days...)
		r.valid(t, "obs.fx_rate", "USDJPY", days...)
		want := []jobrequest.Request{req("fx_refresh", "2026-11-04"), req("bars_refresh", "2026-11-04")}
		wantCGRequests(t, "catch-up", r.pass(t), want...)
		r.post.finishOpen(jobrequest.StateDone, reasonCompleted, nil) // asked and ran today, the gap is still there
		r.clk.Advance(time.Minute)
		wantCGRequests(t, "inside the backoff", r.pass(t))

		if err := r.host.recoverHistoryGaps(t.Context()); err != nil {
			t.Fatal(err)
		}
		wantCGRequests(t, "history back", r.post.requests()[len(want):], want...)
	})
	t.Run("iv_history", func(t *testing.T) {
		t.Parallel()
		ds := ivHistoryDataset(t)
		const day = "2026-11-02"
		cov := cuCoverage{days: cuDays, gap: map[string]coverage.State{ds: coverage.StateMissing}, only: map[contracts.Day]bool{day: true}}
		r := newCURig(t, cov)
		if _, err := r.host.catchUp(t.Context()); err != nil {
			t.Fatal(err)
		}
		before := len(r.post.enqueued)
		if _, err := r.host.catchUp(t.Context()); err != nil || len(r.post.enqueued) != before {
			t.Fatalf("second catch-up: enqueued %d more, err %v; the day is taken today", len(r.post.enqueued)-before, err)
		}
		if err := r.host.recoverHistoryGaps(t.Context()); err != nil {
			t.Fatal(err)
		}
		got := r.post.enqueued[before:]
		if len(got) != 1 || got[0].JobID != "iv_history" || got[0].Day != day {
			t.Fatalf("history back enqueued %+v, want iv_history %s", got, day)
		}
	})
}

// historyRig is a gateway pass wired as production wires it (wireReconnect) over a host with a bars and a fx gap.
func historyRig(t *testing.T) (*cgRig, *fakeHealth, gatewayPasser) {
	t.Helper()
	r := newCGRig(t, ny(6, 17, 0), barsContract("2026-11-02", "AAPL"), fxContract("2026-11-02"))
	days := slices.DeleteFunc(cgDays("2026-11-02", "2026-11-06"), func(d string) bool { return d == "2026-11-04" })
	r.valid(t, "obs.price_bar", "AAPL", days...)
	r.valid(t, "obs.fx_rate", "USDJPY", days...)
	fh := &fakeHealth{}
	p := &gatewayPass{
		src: gatewaySource{entries: []gatewayEntry{{alias: "main", socket: "/s/m"}}, dial: fakeDial(map[string]*fakeHealth{"/s/m": fh})},
		n:   &recordingGateways{},
		clk: r.clk,
		log: slog.New(slog.DiscardHandler),
	}
	wireReconnect(p, r.host)
	return r, fh, p
}

func historyAt(t *testing.T, p gatewayPasser, fh *fakeHealth, state string, farmSince time.Time) {
	t.Helper()
	fh.h = broker.Health{State: state, Farms: []broker.Farm{{Name: "ushmds", Up: state == "up", Since: farmSince}}}
	if _, err := p.pass(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestSchedulerWiresHistoryRecoveryBackfill(t *testing.T) {
	t.Parallel()
	// covers: A6
	want := []jobrequest.Request{req("fx_refresh", "2026-11-04"), req("bars_refresh", "2026-11-04")}
	t0 := ny(6, 9, 0)
	t.Run("farm_broken then up", func(t *testing.T) {
		t.Parallel()
		r, fh, p := historyRig(t)
		historyAt(t, p, fh, "up", t0)
		wantCGRequests(t, "first observation", r.post.requests())
		historyAt(t, p, fh, "farm_broken", t0)
		wantCGRequests(t, "while broken", r.post.requests())
		historyAt(t, p, fh, "up", t0.Add(time.Hour))
		wantCGRequests(t, "history back", r.post.requests(), want...)
		r.post.finishOpen(jobrequest.StateDone, reasonCompleted, nil)
		historyAt(t, p, fh, "up", t0.Add(time.Hour))
		wantCGRequests(t, "stays up", r.post.requests(), want...)
	})
	t.Run("up since moves", func(t *testing.T) {
		t.Parallel()
		r, fh, p := historyRig(t)
		historyAt(t, p, fh, "up", t0)
		historyAt(t, p, fh, "up", t0.Add(time.Hour)) // the recovery round was shorter than a pass
		wantCGRequests(t, "history back", r.post.requests(), want...)
	})
}
