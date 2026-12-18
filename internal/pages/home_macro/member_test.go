package home_macro_test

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
	"github.com/andrewrong/optdesk/internal/compute/liquidityapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/home_macro"
	"github.com/andrewrong/optdesk/internal/pages/pagestest"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/macroevent"
)

const (
	day     = "2026-11-05"
	weekAgo = "2026-10-29"
)

var zone = time.FixedZone("CST", 8*3600)
var generated = time.Date(2026, 11, 6, 9, 30, 0, 0, zone)

func row(t *testing.T, d, value, band string) contracts.ReadingRecord {
	t.Helper()
	tm, err := time.Parse("2006-01-02", d)
	if err != nil {
		t.Fatal(err)
	}
	r := contracts.ReadingRecord{
		Name: "macro.ease", Version: 2, SubjectKind: "market", Subject: "WALCL",
		Day: types.SerializableDate{Time: tm}, Rev: 1, State: "ok", Value: &value,
	}
	params := `[{"param":"hy_oas.data_day","value_num":null,"value_tag":"` + d + `"},{"param":"band","value_num":null,"value_tag":"` + band + `"}]`
	if err := json.Unmarshal([]byte(params), &r.Parameters); err != nil {
		t.Fatal(err)
	}
	return r
}

func readerOf(rows ...contracts.ReadingRecord) compute.ReadingFunc {
	return func(_ context.Context, name, kind, subject string, from, to contracts.Day) ([]contracts.ReadingRecord, error) {
		var out []contracts.ReadingRecord
		for _, r := range rows {
			d := contracts.Day(r.Day.Format("2006-01-02"))
			if r.Name == name && r.SubjectKind == kind && r.Subject == subject && d >= from && d <= to {
				out = append(out, r)
			}
		}
		return out, nil
	}
}

func build(t *testing.T, read compute.ReadingFunc) []byte {
	t.Helper()
	b, err := home_macro.Build(context.Background(), home_macro.Config{
		RunID: "run-test", BuildID: "build-test", Scope: "scope-test", Zone: zone, Read: read,
	}, day, generated)
	if err != nil {
		t.Fatal(err)
	}
	validate(t, b)
	return b
}

func validate(t *testing.T, b []byte) {
	t.Helper()
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	c.UseLoader(pagestest.FileLoader{})
	s, err := c.Compile("https://optdesk.invalid/schemas/page.macro_summary.v2.json")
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

func decode(t *testing.T, b []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestGoldenOK(t *testing.T) {
	t.Parallel()
	got := build(t, readerOf(row(t, day, "56.04", "steady"), row(t, weekAgo, "56.24", "steady")))
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, got, "", "  "); err != nil {
		t.Fatal(err)
	}
	pretty.WriteByte('\n')
	if os.Getenv("UPDATE_GOLDEN") != "" {
		if err := os.WriteFile(filepath.Join("testdata", "ok.golden.json"), pretty.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(filepath.Join("testdata", "ok.golden.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(pretty.Bytes(), want) {
		t.Fatalf("golden differs:\n%s", pretty.Bytes())
	}
}

func TestEventsAreNotBuilt(t *testing.T) {
	t.Parallel()
	m := decode(t, build(t, readerOf(row(t, day, "56", "steady"))))
	card := m["card"].(map[string]any)
	if ev := card["events"].([]any); len(ev) != 0 {
		t.Fatalf("events = %v", ev)
	}
	gaps := card["gaps"].([]any)
	last := gaps[len(gaps)-1].(map[string]any)
	if last["reason"] != "not_built" || m["run_status"] != "partial" {
		t.Fatalf("gaps = %v, status = %v", gaps, m["run_status"])
	}
}

func TestNilReadIsNoReaderGap(t *testing.T) {
	t.Parallel()
	card := decode(t, build(t, nil))["card"].(map[string]any)
	if g := card["ease"].(map[string]any); g["reason"] != "no_reader" {
		t.Fatalf("ease = %v", g)
	}
}

func TestNoReadingIsNoDataGap(t *testing.T) {
	t.Parallel()
	m := decode(t, build(t, readerOf()))
	if g := m["card"].(map[string]any)["ease"].(map[string]any); g["reason"] != "no_data" {
		t.Fatalf("ease = %v", g)
	}
	if dt := m["data_times"].([]any); len(dt) != 0 {
		t.Fatalf("data_times = %v", dt)
	}
}

func TestWeekChangeNeedsLastWeek(t *testing.T) {
	t.Parallel()
	card := decode(t, build(t, readerOf(row(t, day, "56", "looser"))))["card"].(map[string]any)
	ease := card["ease"].(map[string]any)
	if g := ease["week_change"].(map[string]any); g["reason"] != "no_data" {
		t.Fatalf("week_change = %v", g)
	}
}

func TestReaderErrorIsError(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	read := func(context.Context, string, string, string, contracts.Day, contracts.Day) ([]contracts.ReadingRecord, error) {
		return nil, boom
	}
	_, err := home_macro.Build(context.Background(), home_macro.Config{
		RunID: "r", BuildID: "b", Scope: "s", Zone: zone, Read: read,
	}, day, generated)
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
}

func TestBadConfigIsError(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]home_macro.Config{
		"nil zone": {RunID: "r", BuildID: "b", Scope: "s"},
		"bad id":   {RunID: "r r", BuildID: "b", Scope: "s", Zone: zone},
	} {
		if _, err := home_macro.Build(context.Background(), c, day, generated); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if _, err := home_macro.Build(context.Background(), home_macro.Config{RunID: "r", BuildID: "b", Scope: "s", Zone: zone}, "nope", generated); err == nil {
		t.Error("bad day: no error")
	}
}

type seriesFake struct {
	points []contracts.SeriesPoint
	err    error
}

func (s seriesFake) SeriesPoints(_ context.Context, id string, _, _ contracts.Day) ([]contracts.SeriesPoint, error) {
	if s.err != nil {
		return nil, s.err
	}
	if id != "WRESBAL" {
		return nil, errors.New("only WRESBAL is read, got " + id)
	}
	return s.points, nil
}

func wresbal(t *testing.T, d string, v float64) contracts.SeriesPoint {
	t.Helper()
	tm, err := time.Parse("2006-01-02", d)
	if err != nil {
		t.Fatal(err)
	}
	return contracts.SeriesPoint{ObservationDate: types.SerializableDate{Time: tm}, RealtimeStart: types.SerializableDate{Time: tm}, Value: &v}
}

func reservesResult(level, change string) liquidityapi.Result {
	return liquidityapi.Result{
		Reserves:   liquidityapi.Num{Value: level, Day: "2026-11-04"},
		Reserves4w: liquidityapi.Change{Num: liquidityapi.Num{Value: change, Day: "2026-11-04"}, Weeks: 4, From: "2026-10-07"},
	}
}

func buildReserves(t *testing.T, s store.SeriesReader, res liquidityapi.Result, read compute.ReadingFunc) []byte {
	t.Helper()
	var got liquidityapi.Input
	b, err := home_macro.Build(context.Background(), home_macro.Config{
		RunID: "run-test", BuildID: "build-test", Scope: "scope-test", Zone: zone, Read: read,
		Series: s, LiquidityParams: liquidityapi.Params{DailyMaxAgeDays: 4},
		Liquidity: func(in liquidityapi.Input) liquidityapi.Result {
			got = in
			return res
		},
	}, day, generated)
	if err != nil {
		t.Fatal(err)
	}
	validate(t, b)
	if s != nil {
		if got.Day != day || got.Params.DailyMaxAgeDays != 4 || len(got.WRESBAL) != 1 || got.WALCL != nil || got.SOFR != nil {
			t.Fatalf("input = %+v, want the WRESBAL series alone", got)
		}
	}
	return b
}

func sayOf(t *testing.T, b []byte) string {
	t.Helper()
	return decode(t, b)["card"].(map[string]any)["say"].(string)
}

func TestSayIsReservesFact(t *testing.T) {
	t.Parallel()
	s := seriesFake{points: []contracts.SeriesPoint{wresbal(t, "2026-11-04", 2.97e12)}}
	read := readerOf(row(t, day, "56.04", "steady"), row(t, weekAgo, "56.24", "steady"))
	cases := []struct{ level, change, want string }{
		{"2970000000000", "-40000000000", "准备金 $3.0tn，4 周 −$40bn（2026-11-04）。"},
		{"2970000000000", "48000000000", "准备金 $3.0tn，4 周 +$48bn（2026-11-04）。"},
		{"820000000000", "0", "准备金 $820bn，4 周 $0bn（2026-11-04）。"},
		{"1000000000000", "-400000000", "准备金 $1.0tn，4 周 $0bn（2026-11-04）。"},
	}
	for _, tc := range cases {
		if got := sayOf(t, buildReserves(t, s, reservesResult(tc.level, tc.change), read)); got != tc.want {
			t.Errorf("say = %q, want %q", got, tc.want)
		}
	}
}

func TestSayMissingReserves(t *testing.T) {
	t.Parallel()
	s := seriesFake{points: []contracts.SeriesPoint{wresbal(t, "2026-11-04", 2.97e12)}}
	stale := reservesResult("2970000000000", "1")
	stale.Reserves.Reason = compute.StaleInput
	noDay := reservesResult("2970000000000", "1")
	noDay.Reserves4w.Reason = liquidityapi.MissingInput
	cases := map[string]struct {
		s   store.SeriesReader
		res liquidityapi.Result
	}{
		"no series":      {nil, reservesResult("2970000000000", "1")},
		"stale figure":   {s, stale},
		"missing 4w day": {s, noDay},
	}
	for name, tc := range cases {
		b := buildReserves(t, tc.s, tc.res, nil)
		if got := sayOf(t, b); got != "准备金：暂无数据。" {
			t.Errorf("%s: say = %q", name, got)
		}
		found := false
		for _, g := range decode(t, b)["card"].(map[string]any)["gaps"].([]any) {
			if g.(map[string]any)["reason"] == "no_data" && g.(map[string]any)["text"] == "准备金：暂无数据" {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: no no_data gap in %s", name, b)
		}
	}
}

func TestSayHasNoEaseWords(t *testing.T) {
	t.Parallel()
	s := seriesFake{points: []contracts.SeriesPoint{wresbal(t, "2026-11-04", 2.97e12)}}
	read := readerOf(row(t, day, "56.04", "steady"), row(t, weekAgo, "56.24", "steady"))
	for _, b := range [][]byte{
		buildReserves(t, s, reservesResult("2970000000000", "1000000000"), read),
		buildReserves(t, nil, liquidityapi.Result{}, read),
	} {
		say := sayOf(t, b)
		if strings.Contains(say, "宽松度") || strings.Contains(say, "较上周") {
			t.Errorf("say = %q", say)
		}
	}
}

func TestSayUnchangedWithoutLiquidity(t *testing.T) {
	t.Parallel()
	b, err := home_macro.Build(context.Background(), home_macro.Config{
		RunID: "run-test", BuildID: "build-test", Scope: "scope-test", Zone: zone,
		Read:   readerOf(row(t, day, "56.04", "steady"), row(t, weekAgo, "56.24", "steady")),
		Series: seriesFake{err: errors.New("must not be read")},
	}, day, generated)
	if err != nil {
		t.Fatal(err)
	}
	if got := sayOf(t, b); got != "宽松度 中性，较上周 −0.2。" {
		t.Errorf("say = %q", got)
	}
	if got := sayOf(t, build(t, nil)); got != "宽松度：暂无数据。" {
		t.Errorf("say = %q", got)
	}
}

func TestReservesSeriesErrorFailsBuild(t *testing.T) {
	t.Parallel()
	_, err := home_macro.Build(context.Background(), home_macro.Config{
		RunID: "run-test", BuildID: "build-test", Scope: "scope-test", Zone: zone,
		Series: seriesFake{err: errors.New("boom")}, Liquidity: func(liquidityapi.Input) liquidityapi.Result { return liquidityapi.Result{} },
	}, day, generated)
	if err == nil {
		t.Fatal("want an error")
	}
}

func TestGoldenReserves(t *testing.T) {
	t.Parallel()
	s := seriesFake{points: []contracts.SeriesPoint{wresbal(t, "2026-11-04", 2.97e12)}}
	got := buildReserves(t, s, reservesResult("2970000000000", "-40000000000"),
		readerOf(row(t, day, "56.04", "steady"), row(t, weekAgo, "56.24", "steady")))
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, got, "", "  "); err != nil {
		t.Fatal(err)
	}
	pretty.WriteByte('\n')
	if os.Getenv("UPDATE_GOLDEN") != "" {
		if err := os.WriteFile(filepath.Join("testdata", "reserves.golden.json"), pretty.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(filepath.Join("testdata", "reserves.golden.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(pretty.Bytes(), want) {
		t.Fatalf("golden differs:\n%s", pretty.Bytes())
	}
}

type fakeEvents struct {
	rows     []macroevent.Event
	err      error
	calls    int
	from, to contracts.Day
}

func (f *fakeEvents) Between(_ context.Context, from, to contracts.Day) ([]macroevent.Event, error) {
	f.calls++
	f.from, f.to = from, to
	return f.rows, f.err
}

func (f *fakeEvents) Kinds(context.Context) ([]macroevent.Kind, error) { return nil, nil }

func buildEvents(t *testing.T, ev macroevent.Reader) ([]byte, error) {
	t.Helper()
	return home_macro.Build(context.Background(), home_macro.Config{
		RunID: "run-test", BuildID: "build-test", Scope: "scope-test", Zone: zone,
		Read: readerOf(row(t, day, "56.04", "steady"), row(t, weekAgo, "56.24", "steady")), Events: ev,
	}, day, generated)
}

func evRow(kind, date string) macroevent.Event {
	return macroevent.Event{Kind: kind, Source: "fred", Date: contracts.Day(date), RunDay: day}
}

func TestEventsListKeptKindsInOrder(t *testing.T) {
	t.Parallel()
	f := &fakeEvents{rows: []macroevent.Event{evRow("cpi", "2026-11-12"), evRow("ppi", "2026-11-13"), evRow("fomc", "2026-12-09")}}
	b, err := buildEvents(t, f)
	if err != nil {
		t.Fatal(err)
	}
	validate(t, b)
	if f.calls != 1 || f.from != "2026-11-05" || f.to != "2027-01-04" {
		t.Fatalf("calls = %d, window = %s..%s", f.calls, f.from, f.to)
	}
	card := decode(t, b)["card"].(map[string]any)
	ev := card["events"].([]any)
	if len(ev) != 2 {
		t.Fatalf("events = %v", ev)
	}
	first := ev[0].(map[string]any)
	if first["date"] != "2026-11-12" || first["name_text"] != "CPI" || first["when_text"] != "仅日期" {
		t.Fatalf("first = %v", first)
	}
	if p := first["previous"].(map[string]any); p["reason"] != "not_built" || p["text"] != "前值：尚未建成" {
		t.Fatalf("previous = %v", p)
	}
	if ev[1].(map[string]any)["name_text"] != "FOMC 议息" {
		t.Fatalf("second = %v", ev[1])
	}
	for _, g := range card["gaps"].([]any) {
		if g.(map[string]any)["reason"] == "not_built" {
			t.Fatalf("gaps = %v", card["gaps"])
		}
	}
}

func TestEventsAreCutToEight(t *testing.T) {
	t.Parallel()
	f := &fakeEvents{}
	for i := 1; i <= 9; i++ {
		f.rows = append(f.rows, evRow("gdp", "2026-11-0"+string(rune('0'+i))))
	}
	b, err := buildEvents(t, f)
	if err != nil {
		t.Fatal(err)
	}
	validate(t, b)
	ev := decode(t, b)["card"].(map[string]any)["events"].([]any)
	if len(ev) != 8 || ev[7].(map[string]any)["date"] != "2026-11-08" {
		t.Fatalf("events = %v", ev)
	}
}

func TestNoStoredEventsIsNoDataGap(t *testing.T) {
	t.Parallel()
	b, err := buildEvents(t, &fakeEvents{rows: []macroevent.Event{evRow("ppi", "2026-11-13")}})
	if err != nil {
		t.Fatal(err)
	}
	validate(t, b)
	card := decode(t, b)["card"].(map[string]any)
	if len(card["events"].([]any)) != 0 {
		t.Fatalf("events = %v", card["events"])
	}
	gaps := card["gaps"].([]any)
	g := gaps[len(gaps)-1].(map[string]any)
	if len(gaps) != 1 || g["reason"] != "no_data" || g["text"] != "未来 60 天没有存下的宏观事件" {
		t.Fatalf("gaps = %v", gaps)
	}
}

func TestEventsReadErrorIsGap(t *testing.T) {
	t.Parallel()
	b, err := buildEvents(t, &fakeEvents{err: errors.New("boom")})
	if err != nil {
		t.Fatalf("Build err = %v", err)
	}
	validate(t, b)
	card := decode(t, b)["card"].(map[string]any)
	if ev := card["events"].([]any); len(ev) != 0 {
		t.Fatalf("events = %v", ev)
	}
	gaps := card["gaps"].([]any)
	if len(gaps) != 1 || gaps[0].(map[string]any)["reason"] != "no_reader" {
		t.Fatalf("gaps = %v", gaps)
	}
}

func TestGoldenEvents(t *testing.T) {
	t.Parallel()
	f := &fakeEvents{rows: []macroevent.Event{evRow("cpi", "2026-11-12"), evRow("fomc", "2026-12-09"), evRow("boj", "2026-12-19")}}
	got, err := buildEvents(t, f)
	if err != nil {
		t.Fatal(err)
	}
	validate(t, got)
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, got, "", "  "); err != nil {
		t.Fatal(err)
	}
	pretty.WriteByte('\n')
	if os.Getenv("UPDATE_GOLDEN") != "" {
		if err := os.WriteFile(filepath.Join("testdata", "events.golden.json"), pretty.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(filepath.Join("testdata", "events.golden.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(pretty.Bytes(), want) {
		t.Fatalf("golden differs:\n%s", pretty.Bytes())
	}
}

func collectTexts(v any, keys map[string]bool, out *[]string) {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			if s, ok := e.(string); ok && keys[k] {
				*out = append(*out, s)
				continue
			}
			collectTexts(e, keys, out)
		}
	case []any:
		for _, e := range x {
			collectTexts(e, keys, out)
		}
	}
}

func TestCardTextsAreChinese(t *testing.T) {
	t.Parallel()
	han := regexp.MustCompile(`\p{Han}`)
	keys := map[string]bool{"say": true, "text": true, "when_text": true}
	cases := map[string]home_macro.Config{
		"no reader":    {},
		"empty reader": {Read: readerOf(), Events: &fakeEvents{}},
		"one event":    {Read: readerOf(), Events: &fakeEvents{rows: []macroevent.Event{evRow("cpi", "2026-11-12")}}},
	}
	for name, c := range cases {
		c.RunID, c.BuildID, c.Scope, c.Zone = "run-test", "build-test", "scope-test", zone
		b, err := home_macro.Build(context.Background(), c, day, generated)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var texts []string
		collectTexts(decode(t, b)["card"], keys, &texts)
		if len(texts) == 0 {
			t.Fatalf("%s: no text fields", name)
		}
		for _, s := range texts {
			if !han.MatchString(s) {
				t.Errorf("%s: text %q holds no Chinese character", name, s)
			}
		}
	}
}

func TestCardDateIsHonest(t *testing.T) {
	t.Parallel()
	r := row(t, day, "55", "steady")
	extra := `[{"param":"hy_oas.data_day","value_num":null,"value_tag":"2026-11-05"},` +
		`{"param":"nfci.data_day","value_num":null,"value_tag":"2026-10-30"},` +
		`{"param":"band","value_num":null,"value_tag":"steady"}]`
	r.Parameters = nil
	if err := json.Unmarshal([]byte(extra), &r.Parameters); err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Card struct {
			Stale struct {
				DataTime string `json:"data_time"`
				Text     string
			}
			DataTimesText string `json:"data_times_text"`
		}
	}
	if err := json.Unmarshal(build(t, readerOf(r)), &doc); err != nil {
		t.Fatal(err)
	}
	if got := doc.Card.Stale.Text; got != "数据日 10-30 至 11-05" {
		t.Errorf("stale text = %q, want the range of the inputs", got)
	}
	if got := doc.Card.Stale.DataTime; !strings.HasPrefix(got, "2026-10-30") {
		t.Errorf("data_time = %q, want the oldest input day", got)
	}
	if !strings.Contains(doc.Card.DataTimesText, "10-30 至 11-05") {
		t.Errorf("data_times_text = %q", doc.Card.DataTimesText)
	}
}

// easeCard is the part of the macro card the fallback tests read.
type easeCard struct {
	DataTimes []struct {
		Source   string `json:"source"`
		DataTime string `json:"data_time"`
	} `json:"data_times"`
	Card struct {
		Say   string `json:"say"`
		Stale struct {
			DataTime   string `json:"data_time"`
			StaleAfter string `json:"stale_after"`
			Text       string `json:"text"`
		} `json:"stale"`
		Ease          json.RawMessage `json:"ease"`
		DataTimesText string          `json:"data_times_text"`
	} `json:"card"`
}

type easeBlock struct {
	Reason string `json:"reason"`
	Text   string `json:"text"`
	Figure struct {
		Value json.Number `json:"value"`
		Text  string      `json:"text"`
	} `json:"figure"`
	WeekChange struct {
		Reason string      `json:"reason"`
		Value  json.Number `json:"value"`
		Text   string      `json:"text"`
	} `json:"week_change"`
}

func easeCardOf(t *testing.T, b []byte) (easeCard, easeBlock) {
	t.Helper()
	var c easeCard
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	var e easeBlock
	if err := json.Unmarshal(c.Card.Ease, &e); err != nil {
		t.Fatal(err)
	}
	return c, e
}

// The target day 2026-11-05 has no reading; 2026-11-03 is the latest day that has one.
func TestEaseFallsBackToLatestReading(t *testing.T) {
	t.Parallel()
	read := readerOf(row(t, "2026-11-01", "40", "tighter"), row(t, "2026-11-03", "56.04", "steady"), row(t, "2026-11-06", "70", "looser"))
	c, e := easeCardOf(t, build(t, read))
	if e.Reason != "" {
		t.Fatalf("ease is a gap %q (%s), want the 2026-11-03 reading", e.Reason, e.Text)
	}
	if e.Figure.Value != "56.0" || e.Figure.Text != "56" {
		t.Fatalf("figure = %+v, want 56.0 from the latest reading on or before the day", e.Figure)
	}
	if c.Card.Say != "宽松度 中性，较上周的变化：暂无数据。" {
		t.Fatalf("say = %q, want the band of the 2026-11-03 reading", c.Card.Say)
	}
}

func TestEaseFallbackShowsReadingDate(t *testing.T) {
	t.Parallel()
	c, e := easeCardOf(t, build(t, readerOf(row(t, "2026-11-03", "56.04", "steady"))))
	if e.Reason != "" {
		t.Fatalf("ease is a gap %q, want the 2026-11-03 reading", e.Reason)
	}
	if c.Card.Stale.DataTime != "2026-11-03T00:00:00+08:00" || c.Card.Stale.Text != "数据日 11-03" {
		t.Errorf("stale = %+v, want the reading's own day 2026-11-03", c.Card.Stale)
	}
	if len(c.DataTimes) != 1 || c.DataTimes[0].Source != "macro_ease" || c.DataTimes[0].DataTime != "2026-11-03T00:00:00+08:00" {
		t.Errorf("data_times = %+v, want macro_ease at 2026-11-03", c.DataTimes)
	}
	if !strings.HasPrefix(c.Card.DataTimesText, "宽松度数据日 11-03。") {
		t.Errorf("data_times_text = %q", c.Card.DataTimesText)
	}
}

func TestEaseFallbackStaleRuleUnchanged(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, readDay, staleAfter string
		stale                     bool
	}{
		// 2026-10-30 is 6 days before the day: stale after 10-30 + 4 days at 09:30, before generated_at.
		{"older than staleDays", "2026-10-30", "2026-11-03T09:30:00+08:00", true},
		// 2026-11-03 + 4 days at 09:30 is after generated_at 2026-11-06 09:30.
		{"within staleDays", "2026-11-03", "2026-11-07T09:30:00+08:00", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c, e := easeCardOf(t, build(t, readerOf(row(t, tc.readDay, "56.04", "steady"))))
			if e.Reason != "" {
				t.Fatalf("ease is a gap %q, want the %s reading", e.Reason, tc.readDay)
			}
			if c.Card.Stale.StaleAfter != tc.staleAfter {
				t.Fatalf("stale_after = %q, want %q", c.Card.Stale.StaleAfter, tc.staleAfter)
			}
			after, err := time.Parse(time.RFC3339, c.Card.Stale.StaleAfter)
			if err != nil {
				t.Fatal(err)
			}
			if got := generated.After(after); got != tc.stale {
				t.Errorf("stale at generated_at = %v, want %v", got, tc.stale)
			}
		})
	}
}

func TestEasePreviousFromFallbackDay(t *testing.T) {
	t.Parallel()
	t.Run("earlier reading gives the previous value", func(t *testing.T) {
		t.Parallel()
		// The used day is 2026-11-03; a week before is 2026-10-27, which has no reading, 2026-10-26 has.
		read := readerOf(row(t, "2026-10-26", "50", "steady"), row(t, "2026-11-03", "56.04", "steady"))
		c, e := easeCardOf(t, build(t, read))
		if e.Reason != "" {
			t.Fatalf("ease is a gap %q, want the 2026-11-03 reading", e.Reason)
		}
		if e.WeekChange.Reason != "" || e.WeekChange.Value != "6.0" || e.WeekChange.Text != "+6.0" {
			t.Fatalf("week_change = %+v, want +6.0 against the 2026-10-26 reading", e.WeekChange)
		}
		if c.Card.Say != "宽松度 中性，较上周 +6.0。" {
			t.Errorf("say = %q", c.Card.Say)
		}
	})
	t.Run("no earlier reading is not built", func(t *testing.T) {
		t.Parallel()
		c, e := easeCardOf(t, build(t, readerOf(row(t, "2026-11-03", "56.04", "steady"))))
		if e.Reason != "" {
			t.Fatalf("ease is a gap %q, want the 2026-11-03 reading", e.Reason)
		}
		if e.WeekChange.Reason != "no_data" || e.WeekChange.Text != "较上周的变化：暂无数据" {
			t.Fatalf("week_change = %+v, want the no_data gap", e.WeekChange)
		}
		if c.Card.Say != "宽松度 中性，较上周的变化：暂无数据。" {
			t.Errorf("say = %q", c.Card.Say)
		}
	})
}

func TestEaseNoReadingAtAllStaysEmpty(t *testing.T) {
	t.Parallel()
	unusable := row(t, "2026-11-04", "56", "steady")
	unusable.State = "failed"
	unusable.Value = nil
	cases := []struct {
		name  string
		read  compute.ReadingFunc
		empty bool
	}{
		{"no rows", readerOf(), true},
		{"only an unusable row", readerOf(unusable), true},
		{"only a later day", readerOf(row(t, "2026-11-06", "56", "steady")), true},
		// The empty reason means no reading at all, not no reading on the day itself.
		{"an earlier reading", readerOf(unusable, row(t, "2026-11-02", "56", "steady")), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			b, err := home_macro.Build(context.Background(), home_macro.Config{
				RunID: "run-test", BuildID: "build-test", Scope: "scope-test", Zone: zone, Read: tc.read,
			}, day, generated)
			if err != nil {
				t.Fatalf("Build err = %v", err)
			}
			validate(t, b)
			c, e := easeCardOf(t, b)
			if !tc.empty {
				if e.Reason != "" {
					t.Fatalf("ease is a gap %q, want the earlier reading", e.Reason)
				}
				return
			}
			if e.Reason != "no_data" || e.Text != "宽松度：暂无数据" {
				t.Fatalf("ease = %+v, want the no_data gap", e)
			}
			if c.Card.Say != "宽松度：暂无数据。" || c.Card.Stale.Text != "无数据日" || len(c.DataTimes) != 0 {
				t.Errorf("say = %q, stale = %+v, data_times = %+v", c.Card.Say, c.Card.Stale, c.DataTimes)
			}
		})
	}
}
