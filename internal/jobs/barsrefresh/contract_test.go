package barsrefresh_test

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/barsrefresh"
	"github.com/andrewrong/optdesk/internal/store/completeness"
)

// namedCal is a weekday calendar that remembers the calendar id it was asked for, so a test can tell which
// session calendar a contract was given.
type namedCal struct {
	completeness.WeekdayCalendar
	id string
}

func TestBarsContractsValidate(t *testing.T) {
	t.Parallel()
	entries := []jobs.WatchEntry{
		{Issuer: "AAPL", Market: "US", Contract: broker.Contract{Symbol: "AAPL", SecType: "STK", Exchange: "SMART", Currency: "USD"}},
		{Issuer: "7203", Market: "JP", Contract: broker.Contract{Symbol: "7203", SecType: "STK", Exchange: "TSEJ", Currency: "JPY"}},
	}
	cs, err := barsrefresh.Contracts(entries, func(id string) completeness.Calendar { return namedCal{id: id} })
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) == 0 {
		t.Fatal("bars_refresh declares no contract")
	}
	calOf := map[string]string{}
	for _, c := range cs {
		if err := c.Validate(); err != nil {
			t.Errorf("contract does not validate: %v", err)
		}
		if c.Dataset != "obs.price_bar" {
			t.Errorf("dataset %q, want obs.price_bar", c.Dataset)
		}
		if _, ok := c.Expected.Start.Time(); !ok {
			t.Errorf("start day %q is not a day", c.Expected.Start)
		}
		if c.Class != completeness.ClassBars || c.Expected.Frequency != completeness.Daily {
			t.Errorf("class %q frequency %q, want bars daily", c.Class, c.Expected.Frequency)
		}
		if !c.Fetch.Backfillable {
			t.Error("bars are fetched by history and can be backfilled")
		}
		nc, ok := c.Expected.Calendar.(namedCal)
		if !ok {
			t.Fatalf("calendar %T is not the one given", c.Expected.Calendar)
		}
		for _, s := range c.Expected.Subjects {
			if prev, dup := calOf[s.ID]; dup {
				t.Errorf("subject %q declared twice (%s and %s)", s.ID, prev, nc.id)
			}
			calOf[s.ID] = nc.id
		}
	}
	for subject, cal := range map[string]string{"AAPL": "XNYS", "index:SPX": "XNYS", "7203": "XTKS", "index:N225": "XTKS"} {
		if got, ok := calOf[subject]; !ok || got != cal {
			t.Errorf("subject %q on calendar %q (declared %v), want %q", subject, got, ok, cal)
		}
	}
}

// covers: A2
func TestBarsFallbackCalendarFromClass(t *testing.T) {
	t.Parallel()
	entries := []jobs.WatchEntry{
		{Issuer: "", Market: "FX", Contract: broker.Contract{Symbol: "USD.JPY", SecType: "CASH", Exchange: "IDEALPRO", Currency: "JPY"}},
	}
	cs, err := barsrefresh.Contracts(entries, func(id string) completeness.Calendar { return namedCal{id: id} })
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cs {
		for _, s := range c.Expected.Subjects {
			if s.ID == "sym:USD.JPY" {
				t.Errorf("fx pair USD.JPY is a subject of the calendar %v", c.Expected.Calendar)
			}
		}
	}
}
