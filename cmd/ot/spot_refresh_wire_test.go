package main

import (
	"context"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/spotrefresh"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/underlying"
)

type spotWireSnap struct{ store.QuoteSnapshotStore }

func (spotWireSnap) UpsertSpotPrices(context.Context, []contracts.SpotPrice) error { return nil }

type spotWireList struct{ underlying.Reader }

type spotWireInst struct{ store.InstrumentStore }

// covers: A7
// TestSpotRefreshScheduledEveryMinute: the production wiring registers a spot_refresh job per market, held off only
// by a down broker (never by --live-quotes), and the job it builds is started every minute from the session open.
func TestSpotRefreshScheduledEveryMinute(t *testing.T) {
	t.Parallel()
	var ids []string
	for _, f := range sortedJobFamilies() {
		if len(f.id) > len("spot_refresh_") && f.id[:len("spot_refresh_")] == "spot_refresh_" {
			ids = append(ids, f.id)
			if r := f.startOff(runOnceConfig{}, true); r != "" {
				t.Errorf("%s is held off with the broker up: %q", f.id, r)
			}
		}
	}
	if len(ids) != 2 {
		t.Fatalf("registered spot_refresh jobs %v, want one per market (US and JP)", ids)
	}
	f := jobFactory{d: deps{newSpotRefresh: spotrefresh.New}, clk: spotWireClock{}, cal: spotWireCal{}, snap: spotWireSnap{}}
	f.list, f.inst = spotWireList{}, spotWireInst{}
	for _, id := range ids {
		j, err := f.spotRefresh(struct{ broker.Broker }{}, id)
		if err != nil || j == nil {
			t.Fatalf("%s: %v", id, err)
		}
		cal, anchor, _, _ := j.(runner.Scheduled).Schedule()
		every, span := j.(runner.Repeated).Repeat()
		if every != time.Minute || span < 6*time.Hour || anchor != "session_open" || cal == "" {
			t.Errorf("%s: calendar %q anchor %q every %v span %v, want a start every minute from the session open", id, cal, anchor, every, span)
		}
	}
}

type spotWireClock struct{}

func (spotWireClock) Now() time.Time { return time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC) }

type spotWireCal struct{ clock.Calendar }

// idSpotJobs stands in for spotrefresh.New in the scheduler rigs: one stub job per market.
func idSpotJobs(spotrefresh.Deps) ([]contracts.Job, error) {
	return []contracts.Job{idJob{id: "spot_refresh_us"}, idJob{id: "spot_refresh_jp"}}, nil
}

var allUSJobs = []string{jobCalendarRefresh, jobComputeFigures, jobEarningsRefresh, jobFredSeries, jobOptionEod, jobOptionEodIndex, jobQuoteSnapshot,
	"spot_refresh_jp", "spot_refresh_us"}
