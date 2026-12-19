package liquidity_page

import (
	"context"
	"encoding/json"
	"strings"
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
	want := []string{"美国 GDP", "PCE 物价", "美联储资产负债表（H.4.1）", "FOMC 纪要", "CPI", "FOMC 议息"}
	var text string
	for _, it := range q5Calendar(t, evs) {
		if it.Kind == "event" {
			text += it.Text
		}
	}
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("missing %q in %q", w, text)
		}
	}
	for _, k := range []string{"gdp", "pce", "h41", "fomc_minutes"} {
		if strings.Contains(text, k) {
			t.Errorf("internal code %q shown in %q", k, text)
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
	if len(cal) != 1 || cal[0].Kind != "quarter_end" || !strings.Contains(cal[0].Text, "美联储资产负债表（H.4.1）") {
		t.Fatalf("calendar = %v, want one merged row", cal)
	}
}
