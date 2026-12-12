package positionmarks

import (
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/store"
)

var (
	usMarket = shared.Market{ID: "position_marks", Calendar: "XNYS", Zone: "America/New_York", Offset: 40 * time.Minute,
		Calendars: []string{"XNYS", "XTKS"}, After: []string{"account_capture"}, Rest: true}
	jpMarket = shared.Market{ID: "position_marks_jp", Calendar: "XTKS", Zone: "Asia/Tokyo", Offset: 40 * time.Minute,
		Calendars: []string{"XNYS", "XTKS"}}
)

func marketEnv(t *testing.T, m shared.Market, now time.Time, ps []store.Position) env {
	t.Helper()
	clk := clockwork.NewFakeClockAt(now)
	e := env{
		m: &fakeMarket{clk: clk, quote: okQuote}, w: &fakeWriter{},
		a:   &fakeAcct{pos: map[string][]store.Position{"a": ps}, err: map[string]error{}},
		clk: clk,
	}
	j, err := newJob(e.m, []string{"a"}, e.a, e.w, clk, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	out, err := WithMarket(j, m)
	if err != nil {
		t.Fatal(err)
	}
	e.j = out.(*job)
	return e
}

func conIDs(rows []int64) []int64 { slices.Sort(rows); return rows }

// covers: A1
func TestMarketInstanceMarksOnlyItsPositions(t *testing.T) {
	t.Parallel()
	ps := []store.Position{pos("a", "c1", 1, "USD"), pos("a", "c1", 2, "JPY"), pos("a", "c1", 3, "USD")}
	for _, c := range []struct {
		m    shared.Market
		want []int64
	}{{usMarket, []int64{1, 3}}, {jpMarket, []int64{2}}} {
		e := marketEnv(t, c.m, t0, ps)
		if e.j.ID() != c.m.ID {
			t.Errorf("id %q, want %q", e.j.ID(), c.m.ID)
		}
		res := e.run()
		if res.Err != nil {
			t.Fatalf("%s: %+v", c.m.ID, res)
		}
		var got []int64
		for _, r := range e.w.rows {
			got = append(got, r.ConID)
		}
		if !slices.Equal(conIDs(got), c.want) {
			t.Errorf("%s marked %v, want %v", c.m.ID, got, c.want)
		}
		var asked []int64
		for _, cs := range e.m.calls {
			for _, c := range cs {
				asked = append(asked, c.ConID)
			}
		}
		if !slices.Equal(conIDs(asked), c.want) {
			t.Errorf("%s asked the gateway for %v, want %v", c.m.ID, asked, c.want)
		}
	}
}

// covers: A1
func TestMarketInstanceWithoutPositionsOfItsMarketIsQuiet(t *testing.T) {
	t.Parallel()
	e := marketEnv(t, jpMarket, t0, []store.Position{pos("a", "c1", 1, "USD")})
	if res := e.run(); res.Err != nil || res.Returned != 0 || len(e.w.rows) != 0 || len(e.m.calls) != 0 {
		t.Fatalf("res %+v rows %d calls %d, want a quiet run", res, len(e.w.rows), len(e.m.calls))
	}
}

// covers: A1
func TestMarketInstanceReadsTheDayOfItsZone(t *testing.T) {
	t.Parallel()
	// 22:00 UTC is 17:00 on 2026-11-05 in New York and 07:00 on 2026-11-06 in Tokyo.
	now := time.Date(2026, 11, 5, 22, 0, 0, 0, time.UTC)
	e := marketEnv(t, jpMarket, now, []store.Position{pos("a", "c1", 2, "JPY")})
	e.run()
	if e.a.lastDay != "2026-11-06" {
		t.Errorf("the Tokyo instance read positions of %q, want 2026-11-06", e.a.lastDay)
	}
}

// covers: A1
func TestMarketInstanceScheduleAndAfter(t *testing.T) {
	t.Parallel()
	type scheduled interface {
		Schedule() (string, string, string, time.Duration)
		After() []string
	}
	jp := marketEnv(t, jpMarket, t0, nil).j
	if cal, _, _, off := jp.Schedule(); cal != "XTKS" || off != 40*time.Minute {
		t.Errorf("Tokyo schedule %s %v, want XTKS 40m", cal, off)
	}
	if got := scheduled(jp).After(); len(got) != 0 {
		t.Errorf("Tokyo After() = %v, want none (the account job runs after the US close)", got)
	}
	us := marketEnv(t, usMarket, t0, nil).j
	if got := scheduled(us).After(); !slices.Equal(got, []string{"account_capture"}) {
		t.Errorf("US After() = %v", got)
	}
}

// covers: A2
func TestPositionMarksWindowEndAfterSlot(t *testing.T) {
	t.Parallel()
	type windowed interface {
		Window() (string, time.Duration, time.Duration)
	}
	for _, m := range []shared.Market{usMarket, jpMarket} {
		j := marketEnv(t, m, t0, nil).j
		w, ok := any(j).(windowed)
		if !ok {
			t.Fatalf("%s has no Window()", m.ID)
		}
		cal, _, _, slotOff := j.Schedule()
		wcal, open, end := w.Window()
		if wcal != cal || open != 0 {
			t.Errorf("%s window calendar %q open %v, want %q 0", m.ID, wcal, open, cal)
		}
		if end != 50*time.Minute || end <= slotOff {
			t.Errorf("%s window end %v, want 50m (40m slot + 10m run bound)", m.ID, end)
		}
	}
}
