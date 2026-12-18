package liquidity_page

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
)

func q5Calendar(t *testing.T, events []CalendarEvent) []struct{ Day, Kind, Text string } {
	t.Helper()
	in := fixtureInput()
	in.Events = events
	b, err := Build(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	var d pageDoc
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	for _, q := range d.Questions {
		if q.ID == "q5" {
			return q.Calendar
		}
	}
	t.Fatal("no q5")
	return nil
}

// covers: A1
func TestQ5EventNames(t *testing.T) {
	t.Parallel()
	kinds := []string{"gdp", "pce", "h41", "fomc_minutes", "cpi", "fomc"}
	var evs []CalendarEvent
	for _, k := range kinds {
		evs = append(evs, CalendarEvent{Day: contracts.Day("2026-12-23"), Text: k})
	}
	want := map[string]bool{"GDP": true, "PCE": true, "H.4.1": true, "FOMC 纪要": true, "CPI": true, "FOMC 议息": true}
	got := map[string]bool{}
	for _, it := range q5Calendar(t, evs) {
		if it.Kind == "event" {
			got[it.Text] = true
		}
	}
	for w := range want {
		if !got[w] {
			t.Errorf("missing %q in %v", w, got)
		}
	}
	for _, k := range kinds[:4] {
		if got[k] {
			t.Errorf("internal code %q shown", k)
		}
	}
}

// covers: A2
func TestQ5NoDuplicateCalendarDay(t *testing.T) {
	t.Parallel()
	evs := []CalendarEvent{
		{Day: "2026-12-31", Text: "quarter_end"},
		{Day: "2026-12-31", Text: "h41"},
	}
	cal := q5Calendar(t, evs)
	if len(cal) != 2 {
		t.Fatalf("calendar = %v", cal)
	}
	for _, it := range cal {
		if it.Day == "2026-12-31" && it.Kind == "event" && it.Text != "H.4.1" {
			t.Fatalf("duplicate row %v", it)
		}
	}
}
