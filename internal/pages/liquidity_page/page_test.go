package liquidity_page

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/andrewrong/optdesk/internal/compute/liquidityflow"
	ls "github.com/andrewrong/optdesk/internal/compute/liquiditystateapi"
)

const schemaHost = "https://optdesk.invalid/schemas/"

type schemaLoader struct{}

func (schemaLoader) Load(url string) (any, error) {
	file, ok := strings.CutPrefix(url, schemaHost)
	if !ok || strings.ContainsAny(file, "/\\") {
		return nil, fmt.Errorf("unexpected schema url %q", url)
	}
	b, err := os.ReadFile(filepath.Join("../../../contracts/schemas", file))
	if err != nil {
		return nil, err
	}
	return jsonschema.UnmarshalJSON(bytes.NewReader(b))
}

func validate(t *testing.T, b []byte) {
	t.Helper()
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	c.UseLoader(schemaLoader{})
	sch, err := c.Compile(schemaHost + "page.liquidity_page.v1.json")
	if err != nil {
		t.Fatal(err)
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if err := sch.Validate(inst); err != nil {
		t.Fatalf("schema: %v", err)
	}
}

type markerDoc struct {
	Day   string  `json:"day"`
	Value float64 `json:"value"`
	Kind  string  `json:"kind"`
	Text  string  `json:"text"`
}

type shadeDoc struct {
	Day  string `json:"day"`
	Kind string `json:"kind"`
}

type chartDoc struct {
	Unit   string `json:"unit"`
	Series []struct {
		Key    string  `json:"key"`
		Label  string  `json:"label"`
		Points [][]any `json:"points"`
	} `json:"series"`
	Bands    []struct{ From, To float64 } `json:"bands"`
	RefLines []struct {
		Value  float64 `json:"value"`
		Source string  `json:"source"`
	} `json:"ref_lines"`
	Markers  []markerDoc `json:"markers"`
	Shade    []shadeDoc  `json:"shade_days"`
	Summary  string      `json:"summary"`
	Evidence []struct {
		Series string  `json:"series"`
		Day    string  `json:"day"`
		Value  float64 `json:"value"`
	} `json:"evidence"`
}

type pageDoc struct {
	Schema string `json:"schema"`
	Day    string `json:"day"`
	Hero   struct {
		State    string `json:"state"`
		Headline string `json:"headline"`
		Footer   string `json:"footer"`
		Cards    []struct {
			Kind  string  `json:"kind"`
			Value string  `json:"value"`
			Note  string  `json:"note"`
			Day   string  `json:"day"`
			Spark [][]any `json:"spark"`
		} `json:"cards"`
	} `json:"hero"`
	Questions []struct {
		ID      string `json:"id"`
		Summary string `json:"summary"`
		Charts  []struct {
			ID            string              `json:"id"`
			Shape         string              `json:"shape"`
			DefaultWindow string              `json:"default_window"`
			Windows       map[string]chartDoc `json:"windows"`
		} `json:"charts"`
		Calendar []struct{ Day, Kind, Text string } `json:"calendar"`
	} `json:"questions"`
}

func fixtureInput() Input {
	return Input{
		RunID:  "t",
		Now:    time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC),
		Day:    fxDay,
		Reader: fixtureReader(),
		Flow:   liquidityflow.Explain,
		State:  ls.Result{State: ls.Normal},
		Events: []CalendarEvent{{Day: "2026-12-30", Text: "美联储公布利率决议后的会议纪要"}},
	}
}

func buildFixture(t *testing.T) ([]byte, pageDoc) {
	t.Helper()
	b, err := Build(context.Background(), fixtureInput())
	if err != nil {
		t.Fatal(err)
	}
	var d pageDoc
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	return b, d
}

func (d pageDoc) chart(t *testing.T, q, id, window string) chartDoc {
	t.Helper()
	for _, x := range d.Questions {
		if x.ID != q {
			continue
		}
		for _, c := range x.Charts {
			if c.ID == id {
				w, ok := c.Windows[window]
				if !ok {
					t.Fatalf("chart %s has no window %s", id, window)
				}
				return w
			}
		}
	}
	t.Fatalf("no chart %s in %s", id, q)
	return chartDoc{}
}

func (c chartDoc) points(key string) [][]any {
	for _, s := range c.Series {
		if s.Key == key {
			return s.Points
		}
	}
	return nil
}

// covers: A1
func TestLiquidityPageGolden(t *testing.T) {
	t.Parallel()
	b, d := buildFixture(t)
	validate(t, b)
	if d.Schema != "liquidity_page" || d.Day != fxDay {
		t.Fatalf("head = %q %q", d.Schema, d.Day)
	}
	checkHero(t, d)
	checkStructure(t, d)
}

func checkHero(t *testing.T, d pageDoc) {
	t.Helper()
	h := d.Hero
	if h.State != "正常" || h.Footer != "仅作背景，不影响卖 put 决策" || h.Headline == "" || len(h.Cards) != 3 {
		t.Fatalf("hero = %+v", h)
	}
	wantCards := []struct{ kind, value, note, day string }{
		{"quantity", "29,195 亿美元", "11.4%", fxWed},
		{"price", "3 bp", "", fxWed},
		{"spread", "3.12%", "", fxWed},
	}
	for i, w := range wantCards {
		c := h.Cards[i]
		if c.Kind != w.kind || c.Value != w.value || c.Day != w.day || !strings.Contains(c.Note, w.note) || len(c.Spark) < 50 {
			t.Fatalf("card %d = %+v (spark %d), want %+v", i, c, len(c.Spark), w)
		}
	}
	if !strings.Contains(h.Cards[0].Note, "12月2日") {
		t.Fatalf("the ratio card must name the day of the bank assets, %s: %q", fxRatioDay, h.Cards[0].Note)
	}
}

func checkStructure(t *testing.T, d pageDoc) {
	t.Helper()
	ids := map[string][]string{"q1": {"a1", "a2"}, "q2": {"b1", "b2"}, "q3": {"c"}, "q4": {"d1", "d2"}, "q5": nil}
	if len(d.Questions) != 5 {
		t.Fatalf("questions = %d", len(d.Questions))
	}
	for _, q := range d.Questions {
		var got []string
		for _, c := range q.Charts {
			got = append(got, c.ID)
			if c.DefaultWindow != "2y" && c.ID != "b1" && c.ID != "b2" {
				t.Errorf("chart %s default window %q", c.ID, c.DefaultWindow)
			}
		}
		if !slices.Equal(got, ids[q.ID]) || q.Summary == "" {
			t.Errorf("%s charts = %v summary %q", q.ID, got, q.Summary)
		}
	}
	for _, w := range []string{"1y", "2y", "5y", "all"} {
		for _, c := range [][2]string{{"q1", "a1"}, {"q1", "a2"}, {"q3", "c"}, {"q4", "d1"}, {"q4", "d2"}} {
			if n := len(d.chart(t, c[0], c[1], w).Series); n == 0 {
				t.Errorf("chart %s window %s has no series", c[1], w)
			}
		}
	}
}

func TestLiquidityPageQ1(t *testing.T) {
	t.Parallel()
	_, d := buildFixture(t)
	a1 := d.chart(t, "q1", "a1", "2y")
	if got := a1.points("reserves"); got[len(got)-1][0] != fxWed || got[len(got)-1][1].(float64) < 29194.7 || got[len(got)-1][1].(float64) > 29194.8 {
		t.Fatalf("a1 last reserves point = %v, want %s 29194.73", got[len(got)-1], fxWed)
	}
	if a1.points("rrp") == nil {
		t.Fatal("a1 has no rrp series")
	}
	a2 := d.chart(t, "q1", "a2", "1y")
	if len(a2.Bands) != 5 || a2.Bands[0].From > a2.Bands[0].To {
		t.Fatalf("a2 bands = %+v", a2.Bands)
	}
	kinds := []string{}
	for _, m := range a2.Markers {
		kinds = append(kinds, m.Kind)
	}
	for _, k := range []string{"high", "low", "now"} {
		if !slices.Contains(kinds, k) {
			t.Errorf("a2 markers %v lack %s", kinds, k)
		}
	}
}

func TestLiquidityPageQ2(t *testing.T) {
	t.Parallel()
	_, d := buildFixture(t)
	b1 := d.chart(t, "q2", "b1", "2y")
	keys := []string{}
	for _, s := range b1.Series {
		keys = append(keys, s.Key)
	}
	if want := []string{"start", "assets", "tga", "foreign_repo", "other_repo", "currency", "residual", "end"}; !slices.Equal(keys, want) {
		t.Fatalf("b1 series = %v, want %v", keys, want)
	}
	if v := b1.points("tga")[0][1].(float64); v != -1000 {
		t.Fatalf("b1 tga contribution = %v, want -1000 亿美元", v)
	}
	b2 := d.chart(t, "q2", "b2", "2y")
	if len(b2.RefLines) != 2 || b2.RefLines[0].Value <= 0 || b2.RefLines[1].Value != -b2.RefLines[0].Value {
		t.Fatalf("b2 ref lines = %+v", b2.RefLines)
	}
	if n := len(b2.points("change")); n != 105 { // the Wednesdays 2024-12-18 to 2026-12-16 of the 2y window
		t.Fatalf("b2 weeks = %d, want 105", n)
	}
	if !slices.Contains(b2.Shade, shadeDoc{Day: fxWed, Kind: "tax_day"}) {
		t.Fatalf("b2 shade = %+v, want the week of %s marked as holding the tax day 12-15", b2.Shade, fxWed)
	}
	var q2 string
	for _, q := range d.Questions {
		if q.ID == "q2" {
			q2 = q.Summary
		}
	}
	if !strings.Contains(q2, "过去 5 年") || !strings.Contains(q2, "财政部账户增加") {
		t.Fatalf("q2 summary = %q", q2)
	}
}

func TestLiquidityPageQ3(t *testing.T) {
	t.Parallel()
	_, d := buildFixture(t)
	c := d.chart(t, "q3", "c", "all")
	sp := c.points("spread")
	if sp[0][0] != "2021-07-29" {
		t.Fatalf("c starts %v, want 2021-07-29", sp[0])
	}
	if c.points("srf") == nil || len(c.RefLines) != 1 || c.RefLines[0].Value != 0 {
		t.Fatalf("c srf %v ref %+v", c.points("srf") == nil, c.RefLines)
	}
	var high bool
	for _, m := range c.Markers {
		if m.Kind == "high" && m.Day == "2026-09-30" && m.Value > 14.99 && m.Value < 15.01 {
			high = true
		}
	}
	if !high {
		t.Fatalf("c markers = %+v, want a high of 15 bp on 2026-09-30", c.Markers)
	}
	if !slices.Contains(c.Shade, shadeDoc{Day: "2026-09-30", Kind: "quarter_end"}) {
		t.Fatal("c does not shade the quarter-end 2026-09-30")
	}
}

func TestLiquidityPageQ4(t *testing.T) {
	t.Parallel()
	_, d := buildFixture(t)
	d1 := d.chart(t, "q4", "d1", "all")
	for _, day := range []string{"2008-09-15", "2019-09-17", "2020-03-16"} {
		i := slices.IndexFunc(d1.Markers, func(m markerDoc) bool { return m.Kind == "event" && m.Day == day })
		if i < 0 {
			t.Fatalf("d1 has no event marker on %s: %+v", day, d1.Markers)
		}
		if !slices.ContainsFunc(d1.points("baa10y"), func(p []any) bool { return p[0] == day }) {
			t.Fatalf("event %s is not on a day of the Baa series", day)
		}
	}
	if n := len(d.chart(t, "q4", "d1", "1y").Markers); n == 0 {
		t.Fatal("d1 1y has no extreme marker")
	}
}

func TestLiquidityPageQ5(t *testing.T) {
	t.Parallel()
	_, d := buildFixture(t)
	for _, q := range d.Questions {
		if q.ID != "q5" {
			continue
		}
		days := map[string]string{}
		for _, it := range q.Calendar {
			days[it.Day] = it.Kind
		}
		if days["2026-12-31"] != "quarter_end" || days["2026-12-30"] != "event" {
			t.Fatalf("q5 calendar = %v", days)
		}
	}
}

// covers: A4
func TestPlainLanguageBannedWords(t *testing.T) {
	t.Parallel()
	_, d := buildFixture(t)
	texts := []string{d.Hero.Headline}
	for _, c := range d.Hero.Cards {
		texts = append(texts, c.Note)
	}
	for _, q := range d.Questions {
		texts = append(texts, q.Summary)
		for _, c := range q.Charts {
			for _, w := range c.Windows {
				texts = append(texts, w.Summary)
			}
		}
	}
	for _, s := range texts {
		if w, bad := bannedWord(s); bad {
			t.Errorf("banned word %q in %q", w, s)
		}
	}
	for _, s := range []string{"预计下周准备金回升", "建议减仓", "市场将崩盘", "这场危机", "因为TGA上升所以"} {
		if _, bad := bannedWord(s); !bad {
			t.Errorf("bannedWord missed %q", s)
		}
	}
	if _, bad := bannedWord("本周准备金减少 1,234 亿美元"); bad {
		t.Error("a plain sentence was flagged")
	}
}
