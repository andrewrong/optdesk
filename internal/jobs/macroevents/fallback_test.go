package macroevents

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/macroevent"
)

// officialSchedule reads the captured official 2027 schedule: one "kind | url | dates" line per kind.
func officialSchedule(t *testing.T) map[string]handSource {
	t.Helper()
	data, err := os.ReadFile("testdata/official_2027.txt")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]handSource{}
	for line := range strings.Lines(string(data)) {
		f := strings.Split(line, "|")
		if len(f) != 3 {
			t.Fatalf("line %q", line)
		}
		kind := strings.TrimSpace(f[0])
		out[kind] = handSource{Kind: kind, Year: 2027, URL: strings.TrimSpace(f[1]), ReadDay: "2026-12-25", Dates: strings.Fields(f[2])}
	}
	return out
}

func TestHandScheduleCovers2027Releases(t *testing.T) {
	t.Parallel()
	// covers: A5
	want := officialSchedule(t)
	if len(want) != 7 {
		t.Fatalf("sample kinds = %d", len(want))
	}
	srcs, err := parseHand(handBytes)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]handSource{}
	for _, s := range srcs {
		if _, ok := want[s.Kind]; ok && s.Year == 2027 {
			got[s.Kind] = s
		}
	}
	for kind, w := range want {
		g := got[kind]
		if g.URL != w.URL || g.ReadDay != w.ReadDay || !slices.Equal(g.Dates, w.Dates) {
			t.Errorf("%s: got %+v want %+v", kind, g, w)
		}
	}
}

// storedRows is a writer that keeps the rows as obs.macro_event does, one per kind and date, with the delete rules of
// the store: a source replaces its own future rows, and a future date replaces the future rows of the other source.
type storedRows struct {
	rows map[string]map[contracts.Day]string
} // kind -> date -> source

func (s *storedRows) ReplaceFuture(_ context.Context, kind, source string, runDay contracts.Day,
	evs []macroevent.Event) (macroevent.Outcome, error) {
	if s.rows == nil {
		s.rows = map[string]map[contracts.Day]string{}
	}
	if s.rows[kind] == nil {
		s.rows[kind] = map[contracts.Day]string{}
	}
	var latest, stored contracts.Day
	for d, src := range s.rows[kind] {
		if src == source {
			stored = max(stored, d)
		}
	}
	in := map[contracts.Day]bool{}
	for _, e := range evs {
		in[e.Date], latest = true, max(latest, e.Date)
		s.rows[kind][e.Date] = source
	}
	for d, src := range s.rows[kind] {
		if d <= runDay || in[d] {
			continue
		}
		own := src == source && len(evs) > 0 && latest >= stored
		other := src != source && latest > runDay && (source == sourceFRED || d <= latest)
		if own || other {
			delete(s.rows[kind], d)
		}
	}
	return macroevent.Outcome{}, nil
}

// future lists the rows of kind after day as "date source", ascending.
func (s *storedRows) future(kind string, day contracts.Day) []string {
	var out []string
	for d, src := range s.rows[kind] {
		if d > day {
			out = append(out, string(d)+" "+src)
		}
	}
	slices.Sort(out)
	return out
}

func TestReleaseFallsBackToHandSchedule(t *testing.T) {
	t.Parallel()
	// covers: A1
	official := officialSchedule(t)
	// FRED answers cpi with nothing and ppi with the run day only: neither has a date after it.
	src := &fakeSource{dates: map[string][]contracts.Day{"46": {"2027-01-14"}}}
	w := &storedRows{}
	j, sink := newJob(t, src, w)
	if res := runAll(j, "2027-01-14"); res.Err != nil {
		t.Fatal(res.Err)
	}
	for kind, s := range official {
		var want []string
		for _, d := range s.Dates {
			if d > "2027-01-14" {
				want = append(want, d+" file")
			}
		}
		if got := w.future(kind, "2027-01-14"); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", kind, got, want)
		}
	}
	if w.rows["ppi"]["2027-01-14"] != sourceFRED {
		t.Errorf("the run day row of FRED: %v", w.rows["ppi"])
	}
	if text := strings.Join(sink.text, "\n"); !strings.Contains(text, "cpi last 2027-12-10 (来自官方日程文件)") {
		t.Errorf("text = %q", text)
	}
}

func TestReleaseSwitchBackNoDuplicate(t *testing.T) {
	t.Parallel()
	// covers: A3
	src := &fakeSource{dates: map[string][]contracts.Day{}}
	w := &storedRows{}
	j, _ := newJob(t, src, w)
	runAll(j, "2026-12-25")
	if got := w.future("cpi", "2026-12-25"); len(got) != 12 {
		t.Fatalf("file rows: %v", got)
	}
	// FRED is back: the January release moved by a day, February kept its date, and its horizon is shorter.
	src.dates["10"] = []contracts.Day{"2027-01-14", "2027-02-11"}
	runAll(j, "2026-12-26")
	if got, want := w.future("cpi", "2026-12-26"), []string{"2027-01-14 fred", "2027-02-11 fred"}; !slices.Equal(got, want) {
		t.Fatalf("after FRED: %v, want %v", got, want)
	}
	// FRED empty again: the file takes over, and the January release still has one row.
	delete(src.dates, "10")
	runAll(j, "2026-12-27")
	got := w.future("cpi", "2026-12-27")
	if len(got) != 12 || got[0] != "2027-01-13 file" || got[1] != "2027-02-11 file" {
		t.Fatalf("back to the file: %v", got)
	}
}

// warnLines are the warnings of a run.
func warnLines(sink *logSink) string { return strings.Join(sink.warns, "\n") }

func TestReleaseNoFutureDateWarns(t *testing.T) {
	t.Parallel()
	// covers: A6
	// The file ends in December 2027: on 2027-12-31 neither FRED nor the file has a date for the seven kinds.
	j, sink := newJob(t, &fakeSource{}, &storedRows{})
	if res := runAll(j, "2027-12-31"); res.Err != nil {
		t.Fatal(res.Err)
	}
	for kind := range officialSchedule(t) {
		if !strings.Contains(warnLines(sink), "no future date from FRED or the hand file: "+kind) {
			t.Errorf("%s: warnings %q", kind, warnLines(sink))
		}
	}
	// Other kinds are left as they were.
	if strings.Contains(warnLines(sink), "h41") || strings.Contains(warnLines(sink), "fomc") {
		t.Errorf("warnings %q", warnLines(sink))
	}
}

func TestHandScheduleRunningOutWarns(t *testing.T) {
	t.Parallel()
	// The last CPI date of the file is 2027-12-10: 45 days before it is 2027-10-26.
	for day, want := range map[contracts.Day]bool{"2027-10-26": false, "2027-10-27": true} {
		src := &fakeSource{dates: map[string][]contracts.Day{"10": {"2027-11-10"}}}
		j, sink := newJob(t, src, &storedRows{})
		runAll(j, day)
		got := strings.Contains(warnLines(sink), "hand file ends within 45 days, add the next year: cpi")
		if got != want {
			t.Errorf("%s: warned %v, want %v: %q", day, got, want, warnLines(sink))
		}
	}
}

func TestReleasePrefersFREDDates(t *testing.T) {
	t.Parallel()
	// covers: A2
	src := &fakeSource{dates: map[string][]contracts.Day{}}
	for _, r := range releases {
		src.dates[r.id] = []contracts.Day{"2027-01-20"}
	}
	w := &storedRows{}
	j, sink := newJob(t, src, w)
	runAll(j, "2026-12-25")
	for kind := range officialSchedule(t) {
		if got, want := w.future(kind, "2026-12-25"), []string{"2027-01-20 fred"}; !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", kind, got, want)
		}
	}
	if text := strings.Join(sink.text, "\n"); strings.Contains(text, "来自官方日程文件") {
		t.Errorf("text = %q", text)
	}
}
