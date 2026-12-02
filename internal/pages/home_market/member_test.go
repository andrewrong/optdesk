package home_market

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"
	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/contracts/gen"
	"github.com/andrewrong/optdesk/internal/pages/pagestest"
)

var testZone = time.FixedZone("test", 8*3600)

func sdate(s string) types.SerializableDate {
	t, err := time.Parse(dayLayout, s)
	if err != nil {
		panic(err)
	}
	return types.SerializableDate{Time: t}
}

type fakeSeries map[string][]contracts.SeriesPoint

func (f fakeSeries) SeriesPoints(_ context.Context, id string, from, to contracts.Day) ([]contracts.SeriesPoint, error) {
	var out []contracts.SeriesPoint
	for _, p := range f[id] {
		d := p.ObservationDate.Format(dayLayout)
		if d >= string(from) && d <= string(to) {
			out = append(out, p)
		}
	}
	return out, nil
}

func pt(day string, v float64) contracts.SeriesPoint {
	return contracts.SeriesPoint{ObservationDate: sdate(day), RealtimeStart: sdate(day), Value: &v}
}

func reading(day, state, value string) contracts.ReadingRecord {
	r := contracts.ReadingRecord{Day: sdate(day)}
	if state == "ok" {
		r.State = "ok"
	} else {
		r.State = "missing_input"
	}
	if value != "" {
		r.Value = &value
	}
	return r
}

// readings answers market.iv_ibkr from iv, market.rv20 from rv and market.iv_rv20 from diff, all keyed by subject.
func readings(iv, rv, diff map[string]contracts.ReadingRecord) compute.ReadingFunc {
	return func(_ context.Context, name, kind, subject string, _, _ contracts.Day) ([]contracts.ReadingRecord, error) {
		m := iv
		switch {
		case name == figTech && kind == techKind:
			return nil, nil
		case kind != "underlying":
			return nil, errors.New("unexpected reading " + name + " " + kind)
		case name == figRv20:
			m = rv
		case name == figIvRv20:
			m = diff
		case name != figIV:
			return nil, errors.New("unexpected reading " + name + " " + kind)
		}
		if r, ok := m[subject]; ok {
			return []contracts.ReadingRecord{r}, nil
		}
		return nil, nil
	}
}

func config(m map[string]contracts.ReadingRecord) Config { return configRv(m, nil) }

func configRv(iv, rv map[string]contracts.ReadingRecord) Config { return configAll(iv, rv, nil) }

func configAll(iv, rv, diff map[string]contracts.ReadingRecord) Config {
	return Config{RunID: "run1", BuildID: "b1", Scope: "market", Zone: testZone, Readings: readings(iv, rv, diff)}
}

// diffReading is an ok market.iv_rv20 reading of day with the data_day parameter.
func diffReading(day, value string) contracts.ReadingRecord {
	r := reading(day, "ok", value)
	r.Parameters = []gen.ReadingRecordParametersElem{{Param: "data_day", ValueTag: &day}}
	return r
}

func diffAll() map[string]contracts.ReadingRecord {
	return map[string]contracts.ReadingRecord{
		"SPX": diffReading("2026-11-06", "0.032000"),
		"NDX": diffReading("2026-11-06", "0.041000"),
		"RUT": diffReading("2026-11-06", "-0.014000"),
	}
}

var at = time.Date(2026, 11, 6, 21, 30, 0, 0, time.UTC)

func fullSeries() fakeSeries {
	s := fakeSeries{
		"VIXCLS": {pt("2026-11-05", 17.9), pt("2026-11-06", 18.2)},
		"VXNCLS": {pt("2026-11-06", 21)},
		"RVXCLS": {pt("2026-11-06", 23.456)},
	}
	for i, d := range []string{"2026-11-02", "2026-11-03", "2026-11-04", "2026-11-05", "2026-11-06"} {
		s["SP500"] = append(s["SP500"], pt(d, 5000+float64(i)*10.5))
	}
	return s
}

func validateDoc(t *testing.T, b []byte) {
	t.Helper()
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	c.UseLoader(pagestest.FileLoader{})
	s, err := c.Compile("https://optdesk.invalid/schemas/page.market_summary.v3.json")
	if err != nil {
		t.Fatal(err)
	}
	v, err := jsonschema.UnmarshalJSON(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Validate(v); err != nil {
		t.Fatalf("output is invalid: %v\n%s", err, b)
	}
}

func build(t *testing.T, c Config, r fakeSeries) []byte {
	t.Helper()
	b, err := Build(context.Background(), c, r, "2026-11-06", at)
	if err != nil {
		t.Fatal(err)
	}
	validateDoc(t, b)
	return b
}

func TestGolden(t *testing.T) {
	t.Parallel()
	c := configAll(map[string]contracts.ReadingRecord{
		"SPX": reading("2026-11-06", "ok", "0.201234"),
		"NDX": reading("2026-11-06", "ok", "0.245"),
		"RUT": reading("2026-11-06", "ok", "0.2175"),
	}, map[string]contracts.ReadingRecord{
		"SPX": reading("2026-11-06", "ok", "0.162060"),
		"NDX": reading("2026-11-06", "ok", "0.162500"),
		"RUT": reading("2026-11-06", "ok", "0.163500"),
	}, diffAll())
	got := build(t, c, fullSeries())
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, got, "", "  "); err != nil {
		t.Fatal(err)
	}
	pretty.WriteByte('\n')
	want, err := os.ReadFile(filepath.Join("testdata", "ok.golden.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(pretty.Bytes(), want) {
		t.Fatalf("golden differs:\n%s", pretty.String())
	}
}

type doc struct {
	RunStatus string `json:"run_status"`
	Card      struct {
		Say   string `json:"say"`
		Chart struct {
			Points []map[string]any `json:"points"`
		} `json:"chart"`
		IndexTable struct {
			Rows []map[string]any `json:"rows"`
		} `json:"index_table"`
		VolIndices []struct {
			Name  string         `json:"name"`
			Level map[string]any `json:"level"`
		} `json:"vol_indices"`
		Gaps []map[string]any `json:"gaps"`
	} `json:"card"`
}

func parse(t *testing.T, b []byte) doc {
	t.Helper()
	var d doc
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestNoSeriesIsGap(t *testing.T) {
	t.Parallel()
	d := parse(t, build(t, config(nil), fakeSeries{}))
	if d.RunStatus != "partial" {
		t.Fatalf("run_status = %s", d.RunStatus)
	}
	if len(d.Card.Chart.Points) != 0 {
		t.Fatalf("points = %v", d.Card.Chart.Points)
	}
	for _, v := range d.Card.VolIndices {
		if v.Level["kind"] != "gap" {
			t.Errorf("%s level = %v", v.Name, v.Level)
		}
	}
	for _, row := range d.Card.IndexTable.Rows {
		if cell(row, "iv")["kind"] != "gap" {
			t.Errorf("iv = %v", row["iv"])
		}
	}
	if len(d.Card.Gaps) != 3+3+3+3+3+1+1 {
		t.Errorf("gaps = %d", len(d.Card.Gaps))
	}
}

func TestGapTextsAreDistinctAndNameTheirIndex(t *testing.T) {
	t.Parallel()
	d := parse(t, build(t, config(nil), fakeSeries{}))
	seen := map[string]bool{}
	for _, g := range d.Card.Gaps {
		text, _ := g["text"].(string)
		if seen[text] {
			t.Errorf("gap text %q appears twice", text)
		}
		seen[text] = true
	}
	for _, name := range []string{"SPX", "NDX", "RUT"} {
		n := 0
		for text := range seen {
			if strings.HasPrefix(text, name+" ") {
				n++
			}
		}
		if n != 4 {
			t.Errorf("%s: %d gap texts start with its name, want 4 (iv, index iv, rv20, diff)", name, n)
		}
	}
}

func TestOneIndexWithoutSeriesIsGap(t *testing.T) {
	t.Parallel()
	s := fullSeries()
	delete(s, "VXNCLS")
	c := config(map[string]contracts.ReadingRecord{
		"SPX": reading("2026-11-06", "ok", "0.2"),
		"NDX": reading("2026-11-06", "missing_input", ""),
		"RUT": reading("2026-11-06", "ok", "0.0"),
	})
	d := parse(t, build(t, c, s))
	rows := d.Card.IndexTable.Rows
	if cell(rows[0], "iv")["kind"] != "value" || cell(rows[0], "iv")["text"] != "20.0" {
		t.Errorf("SPX iv = %v", rows[0]["iv"])
	}
	for _, i := range []int{1, 2} {
		if cell(rows[i], "iv")["kind"] != "gap" {
			t.Errorf("row %d iv = %v", i, rows[i]["iv"])
		}
	}
	if d.Card.VolIndices[0].Level["kind"] != "value" || d.Card.VolIndices[1].Level["kind"] != "gap" || d.Card.VolIndices[2].Level["kind"] != "value" {
		t.Errorf("vol levels = %+v", d.Card.VolIndices)
	}
	if len(d.Card.Chart.Points) != 5 {
		t.Errorf("points = %d", len(d.Card.Chart.Points))
	}
}

func TestStaleLevelIsGap(t *testing.T) {
	t.Parallel()
	s := fullSeries()
	s["VIXCLS"] = []contracts.SeriesPoint{pt("2026-10-30", 19)}
	d := parse(t, build(t, config(nil), s))
	if d.Card.VolIndices[0].Level["kind"] != "gap" || d.Card.VolIndices[0].Level["reason"] != "stale" {
		t.Errorf("VIX level = %v", d.Card.VolIndices[0].Level)
	}
}

func TestNegativeLevelIsGap(t *testing.T) {
	t.Parallel()
	s := fullSeries()
	s["VXNCLS"] = []contracts.SeriesPoint{pt("2026-11-06", -1)}
	d := parse(t, build(t, config(nil), s))
	if d.Card.VolIndices[1].Level["kind"] != "gap" {
		t.Errorf("VXN level = %v", d.Card.VolIndices[1].Level)
	}
}

func TestReaderErrorIsError(t *testing.T) {
	t.Parallel()
	c := config(nil)
	c.Readings = func(context.Context, string, string, string, contracts.Day, contracts.Day) ([]contracts.ReadingRecord, error) {
		return nil, errors.New("boom")
	}
	if _, err := Build(context.Background(), c, fullSeries(), "2026-11-06", at); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("err = %v", err)
	}
}

func TestBadConfig(t *testing.T) {
	t.Parallel()
	bad := map[string]Config{}
	c := config(nil)
	c.Zone = nil
	bad["zone"] = c
	c = config(nil)
	c.Readings = nil
	bad["readings"] = c
	c = config(nil)
	c.RunID = "bad id!"
	bad["run id"] = c
	for name, c := range bad {
		if _, err := Build(context.Background(), c, fullSeries(), "2026-11-06", at); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if _, err := Build(context.Background(), config(nil), nil, "2026-11-06", at); err == nil {
		t.Error("nil series reader: no error")
	}
	if _, err := Build(context.Background(), config(nil), fullSeries(), "nope", at); err == nil {
		t.Error("bad day: no error")
	}
}

func cell(row map[string]any, key string) map[string]any {
	m, _ := row[key].(map[string]any)
	return m
}

func notBuiltGaps(gs []gap) int {
	n := 0
	for _, g := range gs {
		if g.Reason == "not_built" {
			n++
		}
	}
	return n
}

func TestIndexDiffReadingGivesNoNotBuiltGap(t *testing.T) {
	t.Parallel()
	b := build(t, configAll(nil, nil, diffAll()), fullSeries())
	d := parse(t, b)
	if n := notBuiltGaps(decodeGaps(t, b)); n != 0 {
		t.Fatalf("not_built gaps = %d", n)
	}
	want := []string{"+3.2", "+4.1", "−1.4"}
	for i, r := range d.Card.IndexTable.Rows {
		c := cell(r, "iv_minus_rv20")
		if c["kind"] != "value" || c["text"] == nil || c["unit"] != "vol_points" {
			t.Errorf("row %d cell = %v", i, c)
		}
		if got, _ := c["text"].(string); got != want[i] {
			t.Errorf("row %d text = %q", i, got)
		}
	}
}

func decodeGaps(t *testing.T, b []byte) []gap {
	t.Helper()
	var v struct {
		Card struct {
			Gaps []gap `json:"gaps"`
		} `json:"card"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v.Card.Gaps
}

func TestIndexNoDiffReadingGivesThreeNoDataGaps(t *testing.T) {
	t.Parallel()
	b := build(t, config(nil), fullSeries())
	n := 0
	for _, g := range decodeGaps(t, b) {
		if g.Reason == "no_data" && strings.Contains(g.Text, ivRvNoRow) {
			n++
		}
		if g.Reason == "not_built" {
			t.Errorf("not_built gap %q", g.Text)
		}
	}
	if n != 3 {
		t.Fatalf("no_data diff gaps = %d, want 3", n)
	}
}

func TestDiffNegativeValueMatchesSchema(t *testing.T) {
	t.Parallel()
	b := build(t, configAll(nil, nil, diffAll()), fullSeries()) // build validates against the schema
	row := parse(t, b).Card.IndexTable.Rows[2]
	c := cell(row, "iv_minus_rv20")
	if c["text"] != "−1.4" || c["value"] != -1.4 {
		t.Fatalf("RUT cell = %v", c)
	}
}

func TestDiffGapKeepsRunStatusOk(t *testing.T) {
	t.Parallel()
	iv := map[string]contracts.ReadingRecord{}
	for _, n := range indexNames {
		iv[n] = reading("2026-11-06", "ok", "0.2")
	}
	if got := parse(t, build(t, configAll(iv, nil, nil), fullSeries())).RunStatus; got != "ok" {
		t.Fatalf("run_status = %s", got)
	}
}

func rowWith(t *testing.T, rv map[string]contracts.ReadingRecord) indexRow {
	t.Helper()
	row, _, err := buildRow(context.Background(), configRv(nil, rv), "SPX", time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC), nil)
	if err != nil {
		t.Fatal(err)
	}
	return row
}

func TestRowRv20Values(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ stored, want string }{
		{"0.162060", "16.2"},
		{"0.162500", "16.2"},
		{"0.163500", "16.4"},
		{"0.000500", "0.0"},
		{"0.000000", "0.0"},
	} {
		row := rowWith(t, map[string]contracts.ReadingRecord{"SPX": reading("2026-11-06", "ok", tc.stored)})
		v, ok := row.RV20.(volPoints)
		if !ok || v.Kind != "value" || v.Text != tc.want || string(v.Value) != tc.want || v.Unit != "vol_points" {
			t.Errorf("%s: cell = %+v, want value %s", tc.stored, row.RV20, tc.want)
		}
	}
}

func TestRowRv20NoRowIsNoData(t *testing.T) {
	t.Parallel()
	g, ok := rowWith(t, nil).RV20.(gap)
	if !ok || g.Reason != "no_data" {
		t.Fatalf("RV20 = %+v", g)
	}
}

func TestRowRv20NotOkIsMissingInput(t *testing.T) {
	t.Parallel()
	for _, r := range []contracts.ReadingRecord{
		reading("2026-11-06", "missing_input", ""),
		reading("2026-11-06", "ok", ""),
	} {
		g, ok := rowWith(t, map[string]contracts.ReadingRecord{"SPX": r}).RV20.(gap)
		if !ok || g.Reason != "missing_input" {
			t.Fatalf("RV20 = %+v", g)
		}
	}
}

func TestRowRv20GapLeavesIVOk(t *testing.T) {
	t.Parallel()
	iv := map[string]contracts.ReadingRecord{"SPX": reading("2026-11-06", "ok", "0.2")}
	row, ok, err := buildRow(context.Background(), configRv(iv, nil), "SPX", time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC), nil)
	if err != nil || !ok {
		t.Fatalf("ok = %v err = %v", ok, err)
	}
	if g, isGap := row.RV20.(gap); !isGap || g.Reason != "no_data" {
		t.Fatalf("RV20 = %+v", row.RV20)
	}
}

// diffRows is a Config whose market.iv_rv20 readings of SPX are rows, the others empty.
func diffRows(rows ...contracts.ReadingRecord) Config {
	c := configAll(nil, nil, nil)
	c.Readings = func(_ context.Context, fig, kind, subject string, from, to contracts.Day) ([]contracts.ReadingRecord, error) {
		var in []contracts.ReadingRecord
		if fig == figIvRv20 && kind == "underlying" && subject == "SPX" {
			for _, r := range rows {
				if day := r.Day.Format("2006-01-02"); day >= string(from) && day <= string(to) {
					in = append(in, r)
				}
			}
		}
		return in, nil
	}
	return c
}

func diffCell(t *testing.T, c Config) any {
	t.Helper()
	row, _, err := buildRow(context.Background(), c, "SPX", time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC), nil)
	if err != nil {
		t.Fatal(err)
	}
	return row.IVMinusRV20
}

func TestNewestReadingSkipsNotOkOfToday(t *testing.T) {
	t.Parallel()
	ok := diffReading("2026-11-05", "0.032000")
	ok.Parameters = []gen.ReadingRecordParametersElem{{Param: "data_day", ValueTag: func() *string { s := "2026-11-03"; return &s }()}}
	v, isVal := diffCell(t, diffRows(reading("2026-11-06", "missing_input", ""), ok)).(volPoints)
	if !isVal || v.Text != "+3.2 (11-03)" {
		t.Fatalf("cell = %+v, want +3.2 (11-03)", v)
	}
}

func TestNoOkReadingKeepsNewestGap(t *testing.T) {
	t.Parallel()
	older := reading("2026-11-04", "missing_input", "")
	code := 3
	older.ReasonCode = &code // an older stale_input reading must not be the one shown
	g, isGap := diffCell(t, diffRows(older, reading("2026-11-06", "missing_input", ""))).(gap)
	if !isGap || g.Reason != "missing_input" {
		t.Fatalf("cell = %+v, want the missing_input gap of the newest reading", g)
	}
}

func TestOkReadingOlderThanFiveDaysIsNotUsed(t *testing.T) {
	t.Parallel()
	g, isGap := diffCell(t, diffRows(reading("2026-11-06", "missing_input", ""), diffReading("2026-10-30", "0.032000"))).(gap)
	if !isGap || g.Reason != "missing_input" {
		t.Fatalf("cell = %+v, want the missing_input gap", g)
	}
}

func TestIndexIvGapDoesNotChangeRunStatus(t *testing.T) {
	t.Parallel()
	iv := map[string]contracts.ReadingRecord{}
	for _, n := range indexNames {
		iv[n] = reading("2026-11-06", "ok", "0.2")
	}
	// No stored point: the index IV cell is a Gap, the row (IV ok) does not fail.
	row, ok, err := buildRow(context.Background(), configAll(iv, nil, nil), "NDX", time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, isGap := row.IndexIV.(gap); !isGap || !ok {
		t.Fatalf("index IV = %v, ok = %v: a Gap of the cell must not fail the row", row.IndexIV, ok)
	}
	if got := parse(t, build(t, configAll(iv, nil, diffAll()), fullSeries())).RunStatus; got != "ok" {
		t.Fatalf("run_status = %s", got)
	}
}

func TestIndexIvAndDifferenceKeepOwnDays(t *testing.T) {
	t.Parallel()
	d := time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC)
	diff := diffReading("2026-11-05", "0.032000")
	diff.Parameters = []gen.ReadingRecordParametersElem{{Param: "data_day", ValueTag: func() *string { s := "2026-11-05"; return &s }()}}
	row, _, err := buildRow(context.Background(), diffRows(diff), "SPX", d, []point{{date: d, text: "18.20"}})
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := row.IVMinusRV20.(volPoints); !ok || v.Text != "+3.2 (11-05)" {
		t.Fatalf("difference = %+v", row.IVMinusRV20)
	}
	if v, ok := row.IndexIV.(volPoints); !ok || v.Source != "FRED VIXCLS 11-06" {
		t.Fatalf("index IV = %+v", row.IndexIV)
	}
}

func TestIndexIvCardMatchesSchema(t *testing.T) {
	t.Parallel()
	b := build(t, configAll(nil, nil, diffAll()), fullSeries()) // build validates against the schema
	var d struct {
		Card struct {
			IndexTable struct {
				IndexIV map[string]string `json:"index_iv"`
				Rows    []map[string]any  `json:"rows"`
			} `json:"index_table"`
		} `json:"card"`
	}
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	tbl := d.Card.IndexTable
	if tbl.IndexIV["label"] != "Index IV" || tbl.IndexIV["hint"] == "" || len(tbl.Rows) != 3 {
		t.Fatalf("table = %+v", tbl)
	}
	for i, want := range []string{"FRED VIXCLS 11-06", "FRED VXNCLS 11-06", "FRED RVXCLS 11-06"} {
		if got := cell(tbl.Rows[i], "index_iv")["source"]; got != want {
			t.Errorf("row %d source = %v, want %s", i, got, want)
		}
	}
}

func TestCardTextsAreChinese(t *testing.T) {
	t.Parallel()
	han := regexp.MustCompile(`\p{Han}`)
	for name, series := range map[string]fakeSeries{"no series": {}, "full series": fullSeries()} {
		b := build(t, config(nil), series)
		var v struct {
			Card struct {
				Subtitle     string `json:"subtitle"`
				Say          string `json:"say"`
				VolNote      string `json:"vol_indices_note"`
				DataTimesTxt string `json:"data_times_text"`
				Stale        struct {
					Text string `json:"text"`
				} `json:"stale"`
				Chart struct {
					AriaText  string   `json:"aria_text"`
					EndLabels []string `json:"end_labels"`
				} `json:"chart"`
				Gaps []gap `json:"gaps"`
			} `json:"card"`
		}
		if err := json.Unmarshal(b, &v); err != nil {
			t.Fatal(err)
		}
		c := v.Card
		texts := []string{c.Subtitle, c.Say, c.VolNote, c.DataTimesTxt, c.Stale.Text, c.Chart.AriaText}
		if name == "no series" {
			texts = append(texts, c.Chart.EndLabels...)
		}
		for _, g := range c.Gaps {
			for _, k := range []string{ivNoRow, ivMissing, ivRvNoRow, ivRvMissing, ivRvStaleText, techNoData, techStale, techMissing, chartNoData} {
				if strings.Contains(g.Text, k) {
					texts = append(texts, g.Text)
				}
			}
		}
		for _, s := range texts {
			if !han.MatchString(s) {
				t.Errorf("%s: text %q holds no Chinese character", name, s)
			}
		}
		if len(texts) < 6 {
			t.Errorf("%s: only %d texts checked", name, len(texts))
		}
	}
}

func TestDateLabelsIvRvNamesReadingDataDay(t *testing.T) {
	t.Parallel()
	diff := diffAll()
	r := diffReading("2026-11-06", "0.032000")
	older := "2026-11-04"
	r.Parameters[0].ValueTag = &older // stored on 11-06, built from the data of 11-04
	diff["SPX"] = r
	d := parse(t, build(t, configAll(nil, nil, diff), fullSeries()))
	for _, row := range d.Card.IndexTable.Rows {
		cell, _ := row["iv_minus_rv20"].(map[string]any)
		want := "+4.1"
		if row["name"] == "SPX" {
			want = "+3.2 (11-04)"
		}
		if row["name"] == "RUT" {
			want = "−1.4"
		}
		if cell["text"] != want {
			t.Errorf("%v iv_minus_rv20 text = %v, want %q", row["name"], cell["text"], want)
		}
	}
}
