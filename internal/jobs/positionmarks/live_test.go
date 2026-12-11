package positionmarks

import (
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/jobs/shared"
)

// liveJob is what the runner reads of a job that reads live quotes (runner.Live).
type liveJob interface {
	LiveUntil(day, subjectKey string) (time.Time, bool)
}

func TestPositionMarksPastDayNotCaptured(t *testing.T) {
	// covers: A1
	t.Parallel()
	// t0 is 2026-11-05 16:40 ET and 2026-11-06 06:40 JST.
	for _, c := range []struct {
		m   shared.Market
		day string
		end time.Time // the last instant of the day in the zone of the market
	}{
		{usMarket, "2026-11-04", time.Date(2026, 11, 5, 4, 59, 59, 999999999, time.UTC)},
		{jpMarket, "2026-11-05", time.Date(2026, 11, 5, 14, 59, 59, 999999999, time.UTC)},
	} {
		lj, ok := any(marketEnv(t, c.m, t0, nil).j).(liveJob)
		if !ok {
			t.Fatalf("%s does not tell the runner until when a key can be filled", c.m.ID)
		}
		until, known := lj.LiveUntil(c.day, runKey)
		if !known || !until.Equal(c.end) {
			t.Fatalf("%s day %s: until = %v, %v, want %v", c.m.ID, c.day, until, known, c.end)
		}
		if !t0.After(until) {
			t.Fatalf("%s: a run at %v is not after %v", c.m.ID, t0, until)
		}
	}
}

func TestPositionMarksSameDayStillRuns(t *testing.T) {
	// covers: A2
	t.Parallel()
	for _, c := range []struct {
		m   shared.Market
		day string
	}{{usMarket, "2026-11-05"}, {jpMarket, "2026-11-06"}} {
		e := marketEnv(t, c.m, t0, nil)
		lj, ok := any(e.j).(liveJob)
		if !ok {
			t.Fatalf("%s does not tell the runner until when a key can be filled", c.m.ID)
		}
		until, known := lj.LiveUntil(c.day, runKey)
		if !known || !until.After(t0) {
			t.Fatalf("%s day %s: until = %v, %v, want an instant after %v", c.m.ID, c.day, until, known, t0)
		}
	}
}
