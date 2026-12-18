package macro_page

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"

	"github.com/andrewrong/optdesk/internal/contracts"
)

func groupCfg() Config {
	c := cfg()
	c.Groups = []Group{
		{Key: "rates", Indicators: []Indicator{{SeriesID: "DGS10", Name: "10y", SourceText: "FRED"}, {SeriesID: "DFF", Name: "ff", SourceText: "FRED"}}},
		{Key: "credit", Indicators: []Indicator{{SeriesID: "NFCI", Name: "nfci", SourceText: "FRED"}}},
		{Key: "dollar_japan", Indicators: []Indicator{
			{SeriesID: "DTWEXBGS", Name: "usd", SourceText: "FRED"}, {SeriesID: "DEXJPUS", Name: "yen", SourceText: "FRED"},
			{SeriesID: "IRLTLT01JPM156N", Name: "jgb", SourceText: "FRED"}}},
	}
	return c
}

func monthly(t *testing.T, days ...string) []contracts.SeriesPoint {
	t.Helper()
	var out []contracts.SeriesPoint
	for i, d := range days {
		out = append(out, pt(t, d, d, "percent", new(1+0.25*float64(i))))
	}
	return out
}

func groupSeries(t *testing.T) fakeReader {
	t.Helper()
	return fakeReader{points: map[string][]contracts.SeriesPoint{
		"DGS10":           daily(t, "2026-11-04", 10, 4.0, 0.1),
		"DFF":             daily(t, "2026-11-04", 10, 4.0, 0),
		"NFCI":            daily(t, "2026-11-04", 3, -0.5, 0.01),
		"DTWEXBGS":        daily(t, "2026-11-04", 10, 120, 0.5),
		"DEXJPUS":         daily(t, "2026-11-04", 10, 150, -1),
		"IRLTLT01JPM156N": monthly(t, "2026-09-01", "2026-10-01"),
	}}
}

func TestGroupsKeepOrder(t *testing.T) {
	t.Parallel()
	m := buildWith(t, groupSeries(t), groupCfg())
	var names, groups []string
	for _, r := range m["indicators"].([]any) {
		row := r.(map[string]any)
		names = append(names, row["name"].(string))
		groups = append(groups, row["group"].(string))
	}
	if got := strings.Join(names, ","); got != "10 \u5e74\u671f\u7f8e\u503a\u6536\u76ca\u7387,\u8054\u90a6\u57fa\u91d1\u6709\u6548\u5229\u7387\uff08EFFR\uff09,\u829d\u52a0\u54e5\u8054\u50a8\u91d1\u878d\u72b6\u51b5\u6307\u6570\uff08NFCI\uff09,\u5e7f\u4e49\u7f8e\u5143\u6307\u6570\uff08DXY\uff09,\u7f8e\u5143\u5151\u65e5\u5143\uff08USD/JPY\uff09,\u65e5\u672c 10 \u5e74\u56fd\u503a\u6536\u76ca\u7387" { //nolint:lll // escaped Chinese literal
		t.Fatalf("names %s", got)
	}
	if got := strings.Join(groups, ","); got != "rates,rates,credit,dollar_japan,dollar_japan,dollar_japan" {
		t.Fatalf("groups %s", got)
	}
	row := indicator(m, 3)
	latest := row["latest"].(map[string]any)
	if latest["unit"] != "index_points" || latest["text"] != "124.50" {
		t.Fatalf("level figure %v", latest)
	}
	if latest = indicator(m, 4)["latest"].(map[string]any); latest["unit"] != "jpy_per_usd" {
		t.Fatalf("yen %v", latest)
	}
	if latest = indicator(m, 0)["latest"].(map[string]any); latest["unit"] != "percent" || latest["text"] != "4.9%" {
		t.Fatalf("percent %v", latest)
	}
	if indicator(m, 0)["data_day"] != "2026-11-04" || indicator(m, 0)["hint"] == "" {
		t.Fatalf("row %v", indicator(m, 0))
	}
	if indicator(m, 0)["status"] != "good" || indicator(m, 0)["source_text"] != "FRED" || indicator(m, 0)["detail_href"] != nil {
		t.Fatalf("old fields %v", indicator(m, 0))
	}
}

func TestChangeLabelMatchesLookback(t *testing.T) {
	t.Parallel()
	m := buildWith(t, groupSeries(t), groupCfg())
	if got := indicator(m, 0)["change_text"]; got != "+0.50 \u4e2a\u767e\u5206\u70b9\uff0c\u8f83 5 \u4e2a\u4ea4\u6613\u65e5\u524d" {
		t.Fatalf("rate change %v", got)
	}
	if got := indicator(m, 1)["change_text"]; got != "0.00 \u4e2a\u767e\u5206\u70b9\uff0c\u8f83 5 \u4e2a\u4ea4\u6613\u65e5\u524d" {
		t.Fatalf("flat change %v", got)
	}
	if got := indicator(m, 3)["change_text"]; got != "+2.50 \u70b9\uff0c\u8f83 5 \u4e2a\u4ea4\u6613\u65e5\u524d" {
		t.Fatalf("level change %v", got)
	}
	if got := indicator(m, 4)["change_text"]; got != "-5.00 \u65e5\u5143/\u7f8e\u5143\uff0c\u8f83 5 \u4e2a\u4ea4\u6613\u65e5\u524d" {
		t.Fatalf("yen change %v", got)
	}
	if got := indicator(m, 5)["change_text"]; got != "+0.25 \u4e2a\u767e\u5206\u70b9\uff0c\u8f83\u4e0a\u6708" {
		t.Fatalf("monthly change %v", got)
	}
}

func TestMissingEarlierPointNoChange(t *testing.T) {
	t.Parallel()
	r := groupSeries(t)
	r.points["DGS10"] = daily(t, "2026-11-04", 5, 4, 0.1)
	r.points["IRLTLT01JPM156N"] = monthly(t, "2026-10-01")
	m := buildWith(t, r, groupCfg())
	for _, i := range []int{0, 5} {
		row := indicator(m, i)
		if _, ok := row["change_text"]; ok {
			t.Errorf("row %d has a change: %v", i, row["change_text"])
		}
		if row["status"] != "good" || row["data_day"] == nil {
			t.Errorf("row %d: %v", i, row)
		}
	}
	delete(r.points, "NFCI")
	row := indicator(buildWith(t, r, groupCfg()), 2)
	if row["status"] != "missing" || row["latest"].(map[string]any)["reason"] != "no_data" {
		t.Fatalf("missing row %v", row)
	}
}

func TestEmptyConfigKeepsPayload(t *testing.T) {
	t.Parallel()
	r := fakeReader{points: map[string][]contracts.SeriesPoint{
		"DGS10": {pt(t, "2026-11-03", "2026-11-04", "percent", new(4.25)), pt(t, "2026-11-04", "2026-11-05", "percent", new(4.3))},
		"DGS2":  {pt(t, "2026-11-04", "2026-11-05", "percent", nil)},
	}}
	c := cfg("DGS10", "DGS2")
	c.Indicators[0].DetailHref = "/indicator/DGS10"
	c.Groups = []Group{}
	b, err := Build(t.Context(), r, c, "2026-11-05", fixedAt)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != golden {
		t.Fatalf("got\n%s\nwant\n%s", b, golden)
	}
}

func TestHintsOnlyInZhTexts(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("files %v %v", files, err)
	}
	cjk := func(r rune) bool {
		return unicode.Is(unicode.Han, r) || (r >= 0x3000 && r <= 0x303F) || (r >= 0xFF00 && r <= 0xFFEF)
	}
	for _, f := range files {
		if f == "zh_texts.go" {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if i := bytes.IndexFunc(b, cjk); i >= 0 {
			t.Errorf("%s has CJK text at byte %d", f, i)
		}
	}
}

func TestGroupsOnlyPageKeepsDataDay(t *testing.T) {
	t.Parallel()
	r := fakeReader{points: map[string][]contracts.SeriesPoint{
		"DGS10": {pt(t, "2026-11-04", "2026-11-05", "percent", new(4.2))},
	}}
	c := cfg("DGS10")
	c.Groups = []Group{{Key: "rates", Indicators: c.Indicators}}
	c.Indicators = nil
	b, err := Build(t.Context(), r, c, "2026-11-05", fixedAt)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), `"`+"\u65e0"+``+"\u6570"+``+"\u636e"+``+"\u65e5"+`"`) || strings.Contains(string(b), `"data_times":[]`) {
		t.Fatalf("page with a 2026-11-04 row says no data day: %s", b)
	}
}

func TestNFCIPrintedAsIndex(t *testing.T) {
	t.Parallel()
	r := groupSeries(t)
	r.points["NFCI"] = daily(t, "2026-11-04", 8, -0.5, 0.01)
	m := buildWith(t, r, groupCfg())
	row := indicator(m, 2)
	latest := row["latest"].(map[string]any)
	if latest["unit"] != "index_points" {
		t.Fatalf("unit %v", latest)
	}
	if text, _ := latest["text"].(string); text == "" || strings.Contains(text, "%") {
		t.Fatalf("latest text %q", latest["text"])
	}
	if got := row["change_text"]; got != "+0.05 \u70b9\uff0c\u8f83 5 \u5468\u524d" {
		t.Fatalf("change %v", got)
	}
}
