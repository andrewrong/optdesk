package liquidity_page

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

var (
	fredCode = regexp.MustCompile(`WRBWFRBL|WALCL|WDTGAL|WLRRAL|WLRRAFOIAL|WLFN|TLAACBW027SBOG|RRPONTSYD|RPONTTLD|BAMLH0A0HYM2|BAA10Y|VIXCLS`)
	isoDate  = regexp.MustCompile(`\d{4}-\d{2}-\d{2}`)
)

// covers: A1
func TestTextsHaveNoSeriesCodes(t *testing.T) {
	t.Parallel()
	_, d := buildFixture(t)
	texts := map[string]string{"headline": d.Hero.Headline}
	for _, q := range d.Questions {
		texts[q.ID+" summary"] = q.Summary
		for _, c := range q.Charts {
			for w, ch := range c.Windows {
				texts[q.ID+"/"+c.ID+"/"+w+" note"] = ch.Summary
			}
		}
	}
	for where, s := range texts {
		if m := fredCode.FindString(s); m != "" {
			t.Errorf("%s holds the series code %q: %q", where, m, s)
		}
		if m := isoDate.FindString(s); m != "" {
			t.Errorf("%s holds the date %q: %q", where, m, s)
		}
	}
}

// covers: A2
func TestChartNoteDiffersFromSummary(t *testing.T) {
	t.Parallel()
	_, d := buildFixture(t)
	for _, q := range d.Questions {
		for _, c := range q.Charts {
			for w, ch := range c.Windows {
				if ch.Summary == "" || ch.Summary == q.Summary || strings.Contains(q.Summary, ch.Summary) {
					t.Errorf("%s/%s/%s note %q repeats the summary %q", q.ID, c.ID, w, ch.Summary, q.Summary)
				}
			}
		}
	}
}

// covers: A3
func TestTGAWordedAsAccountIncrease(t *testing.T) {
	t.Parallel()
	_, d := buildFixture(t)
	for _, q := range d.Questions {
		if q.ID != "q2" {
			continue
		}
		for _, want := range []string{"财政部账户增加 1,000 亿美元", "减少 1,234 亿美元"} {
			if !strings.Contains(q.Summary, want) {
				t.Errorf("q2 summary %q lacks %q", q.Summary, want)
			}
		}
		return
	}
	t.Fatal("no q2")
}

// covers: A4
func TestCalendarChineseNamesMergedByDay(t *testing.T) {
	t.Parallel()
	in := fixtureInput()
	in.Events = []CalendarEvent{
		{Day: "2026-12-23", Text: "h41"}, {Day: "2026-12-23", Text: "gdp"}, {Day: "2026-12-23", Text: "pce"},
	}
	b, err := Build(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	var d pageDoc
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	var rows []string
	for _, q := range d.Questions {
		if q.ID != "q5" {
			continue
		}
		for _, it := range q.Calendar {
			if it.Day == "2026-12-23" {
				rows = append(rows, it.Text)
			}
		}
	}
	if len(rows) != 1 {
		t.Fatalf("rows of 12-23 = %q, want one", rows)
	}
	for _, want := range []string{"美联储资产负债表（H.4.1）", "美国 GDP", "PCE 物价", "周三"} {
		if !strings.Contains(rows[0], want) {
			t.Errorf("row %q lacks %q", rows[0], want)
		}
	}
}
