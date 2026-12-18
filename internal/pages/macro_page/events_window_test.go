package macro_page

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/macroevent"
)

func rowDates(m map[string]any) []string {
	var out []string
	for _, r := range eventRows(m) {
		out = append(out, r["date"].(string))
	}
	return out
}

func TestEventsWindowAndCap(t *testing.T) {
	t.Parallel()
	const title = "\u8fd1 7 \u5929\u4e0e\u672a\u6765 7 \u5929"
	f := healthy()
	f.events = append(f.events,
		macroevent.Event{Kind: "cpi", Source: "fred", Date: "2026-10-28"}, // day - 8: outside
		macroevent.Event{Kind: "ppi", Source: "fred", Date: "2026-10-29"}, // day - 7: inside
		macroevent.Event{Kind: "boj", Source: "file", Date: "2026-11-10", RunDay: "2026-10-01"},
		macroevent.Event{Kind: "fomc", Source: "file", Date: "2026-11-12", RunDay: "2026-10-01"}, // day + 7: inside
		macroevent.Event{Kind: "cpi", Source: "fred", Date: "2026-11-13"},                        // day + 8: outside
	)
	c := cfg("A")
	c.Events = f
	m := build(t, fakeReader{}, c, eventsDay)
	if m["events_title"] != title {
		t.Errorf("title %v", m["events_title"])
	}
	want := []string{"2026-10-29", "2026-11-10", "2026-11-12"}
	if got := rowDates(m); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("dates %v want %v", got, want)
	}

	// configured days change the rows and the title
	c.EventPastDays, c.EventFutureDays = 3, 10
	m = build(t, fakeReader{}, c, eventsDay)
	if got := rowDates(m); fmt.Sprint(got) != fmt.Sprint(append(want[1:], "2026-11-13")) {
		t.Errorf("dates %v", got)
	}
	if m["events_title"] != "\u8fd1 3 \u5929\u4e0e\u672a\u6765 10 \u5929" {
		t.Errorf("title %v", m["events_title"])
	}

	// seven past rows and a long future: the past rows never push a coming row out
	f = healthy()
	for i := range 7 {
		d := contracts.Day(fmt.Sprintf("2026-10-%02d", 29+i%3)) // 29, 30, 31
		f.events = append(f.events, macroevent.Event{Kind: "h41", Source: "fred", Date: d})
	}
	f.events = append(f.events,
		macroevent.Event{Kind: "boj", Source: "file", Date: "2026-11-06", RunDay: "2026-10-01"},
		macroevent.Event{Kind: "fomc", Source: "file", Date: "2026-11-07", RunDay: "2026-10-01"})
	for range 19 {
		f.events = append(f.events, macroevent.Event{Kind: "h41", Source: "fred", Date: "2026-11-09"})
	}
	c = cfg("A")
	c.Events = f
	m = build(t, fakeReader{}, c, eventsDay)
	dates := rowDates(m)
	if len(dates) != maxEvents || dates[len(dates)-1] != "2026-11-09" {
		t.Fatalf("rows %d %v", len(dates), dates)
	}
	for _, d := range []string{"2026-11-06", "2026-11-07"} {
		if !strings.Contains(strings.Join(dates, " "), d) {
			t.Errorf("%s not shown in %v", d, dates)
		}
	}
	want2 := fmt.Sprintf(gapEventsNotShown, "2026-11-09", maxEvents, 21)
	found := false
	for _, g := range gapTexts(m) {
		found = found || g == want2
	}
	if !found {
		t.Errorf("gap %q not in %v", want2, gapTexts(m))
	}
}

func TestEventsWindowShowsBojAndFomc(t *testing.T) {
	t.Parallel()
	f := healthy()
	f.events = append(f.events,
		macroevent.Event{Kind: "boj", Source: "file", Date: "2027-01-22", RunDay: "2026-12-01"},
		macroevent.Event{Kind: "fomc", Source: "file", Date: "2027-01-27", RunDay: "2026-12-01"})
	c := cfg("A")
	c.Events = f
	m := build(t, fakeReader{}, c, "2027-01-21")
	if got := rowDates(m); fmt.Sprint(got) != "[2027-01-22 2027-01-27]" {
		t.Errorf("dates %v", got)
	}
}

func TestMissingEventDatesAllNamed(t *testing.T) {
	t.Parallel()
	f := healthy()
	for i := range f.kinds {
		k := &f.kinds[i]
		if k.Source == "fred" && (k.Kind == "jolts" || k.Kind == "cpi" || k.Kind == "employment_situation") {
			k.LastDate = "2026-11-05" // no date after the page day
		}
	}
	m := buildEvents(t, f)
	line, ok := gapWithPrefix(m, gapPrefixNone)
	if !ok {
		t.Fatalf("no line in %v", gapTexts(m))
	}
	for _, name := range []string{"JOLTS", "CPI", "\u975e\u519c\u5c31\u4e1a"} {
		if !strings.Contains(line, name) {
			t.Errorf("%q not named in %q", name, line)
		}
	}
	if strings.Contains(line, "PPI") {
		t.Errorf("PPI has a date: %q", line)
	}
}

func TestPrevValueTexts(t *testing.T) {
	t.Parallel()
	o := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	s := &series{id: "S", pts: map[string]*float64{"2026-09-01": nil}}
	if g := noPoint("S", "lbl", s, o); !strings.Contains(g.Text, "\u6e90\u672a\u516c\u5e03") {
		t.Errorf("source empty: %q", g.Text)
	}

	var walcl []contracts.SeriesPoint
	for d := time.Date(2026, 10, 7, 0, 0, 0, 0, time.UTC); !d.After(time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC)); d = d.AddDate(0, 0, 7) {
		day := d.Format(dayLayout)
		walcl = append(walcl, pt(t, day, day, "usd", f64(6.74e12)))
	}
	r := fakeReader{points: map[string][]contracts.SeriesPoint{"WALCL": walcl}}
	rows := valuesBuild(t, r, evAt("h41", "2026-11-05"), evAt("h41", "2026-11-12"), evAt("h41", "2026-11-19"))
	// the newest stored week is already the previous period (or later): a figure, never an English stale text
	for _, k := range []string{"H.4.1 2026-11-05", "H.4.1 2026-11-12"} {
		if got := previousText(t, rows[k]); got != "$6.74T" {
			t.Errorf("%s previous %q", k, got)
		}
	}
	// two weeks behind: a stale text in Chinese
	reason, text := cellGap(t, rows["H.4.1 2026-11-19"]["previous"])
	if reason != "stale" || strings.Contains(text, "latest stored") || !strings.Contains(text, "2026-11-04") {
		t.Errorf("stale previous %s %q", reason, text)
	}
}

func previousText(t *testing.T, row map[string]any) string {
	t.Helper()
	s, ok := row["previous"].(string)
	if !ok {
		t.Fatalf("previous is not a text: %v", row["previous"])
	}
	return s
}
