package macro_page

import (
	"context"
	"encoding/json"
	"maps"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/glossary_page"
	"github.com/andrewrong/optdesk/internal/pages/pagestest"
	"github.com/andrewrong/optdesk/internal/store"
)

func allSeries(t *testing.T) fakeReader {
	t.Helper()
	r := groupSeries(t)
	maps.Copy(r.points, leadSeries(t).points)
	return r
}

// allGroups lists every grouped series with an English placeholder name, as a caller that does not know the page names.
func allGroups() []Group {
	ids := [][]string{
		{"DFF", "DGS3MO", "DGS2", "DGS10", "T10Y2Y", "T10Y3M", "T10YIE"},
		{"BAMLH0A0HYM2", "NFCI"},
		{"DTWEXBGS", "DEXJPUS", "IRLTLT01JPM156N"},
	}
	keys := []string{"rates", "credit", "dollar_japan"}
	var out []Group
	for i, g := range ids {
		grp := Group{Key: keys[i]}
		for _, id := range g {
			grp.Indicators = append(grp.Indicators, Indicator{SeriesID: id, Name: "placeholder " + id, SourceText: "FRED"})
		}
		out = append(out, grp)
	}
	return out
}

func fullConfig() Config {
	c := cfg()
	c.Groups = allGroups()
	c.Window = windowOf45(true)
	c.Events = healthy()
	c.EventFutureDays = 60
	c.Liquidity = fixedFunc(fullResult())
	v := LiquidityViews{Flow: okFlow(), State: okState()}
	c.Views = func(context.Context, store.SeriesReader, contracts.Day) LiquidityViews { return v }
	return c
}

// covers: A1
func TestWordingFollowsGlossaryOther(t *testing.T) {
	t.Parallel()
	b, err := Build(t.Context(), allSeries(t), fullConfig(), "2026-11-05", fixedAt)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pagestest.WordingProblems(pagestest.TermsOf(glossary_page.Terms()), map[string][]byte{"macro": b}, "placeholder", "FRED", "ICE", "BofA", "OECD", "USD", "JPY", "WRESBAL", "WRBWFRBL", "RRPONTSYD", "SOFR99", "GDP", "h41-flow-v1", "BAMLH0A0HYM2", "BAMLC0A0CM", "BAA10Y", "bp", "bn", "tn", "pp") { //nolint:lll // escaped Chinese literal
		t.Error(p)
	}
}

// covers: A2
func TestMacroNamesZhWithAbbr(t *testing.T) {
	t.Parallel()
	b, err := Build(t.Context(), allSeries(t), fullConfig(), "2026-11-05", fixedAt)
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		Indicators []struct{ Name, Hint string } `json:"indicators"`
	}
	if err := json.Unmarshal(b, &page); err != nil {
		t.Fatal(err)
	}
	// name and the English full name that the hint must carry, per series.
	want := map[string][2]string{
		"DFF":             {"\u8054\u90a6\u57fa\u91d1\u6709\u6548\u5229\u7387\uff08EFFR\uff09", "effective federal funds rate"},
		"DGS3MO":          {"3 \u4e2a\u6708\u671f\u7f8e\u503a\u6536\u76ca\u7387", "3-month Treasury yield"},
		"DGS2":            {"2 \u5e74\u671f\u7f8e\u503a\u6536\u76ca\u7387", "2-year Treasury yield"},
		"DGS10":           {"10 \u5e74\u671f\u7f8e\u503a\u6536\u76ca\u7387", "10-year Treasury yield"},
		"T10Y2Y":          {"10 \u5e74\u51cf 2 \u5e74\u5229\u5dee\uff082s10s\uff09", "2s10s spread"},
		"T10Y3M":          {"10 \u5e74\u51cf 3 \u4e2a\u6708\u5229\u5dee\uff0810y-3m\uff09", "10y-3m spread"},
		"T10YIE":          {"10 \u5e74\u671f\u76c8\u4e8f\u5e73\u8861\u901a\u80c0\u7387\uff08breakeven\uff09", "breakeven inflation"},
		"BAMLH0A0HYM2":    {"\u9ad8\u6536\u76ca\u503a\u5229\u5dee\uff08HY OAS\uff09", "high yield option-adjusted spread"},
		"NFCI":            {"\u829d\u52a0\u54e5\u8054\u50a8\u91d1\u878d\u72b6\u51b5\u6307\u6570\uff08NFCI\uff09", "Chicago Fed national financial conditions index"},
		"DTWEXBGS":        {"\u5e7f\u4e49\u7f8e\u5143\u6307\u6570\uff08DXY\uff09", "US dollar index"},
		"DEXJPUS":         {"\u7f8e\u5143\u5151\u65e5\u5143\uff08USD/JPY\uff09", "USD/JPY"},
		"IRLTLT01JPM156N": {"\u65e5\u672c 10 \u5e74\u56fd\u503a\u6536\u76ca\u7387", "Japan 10-year government bond yield"},
	}
	var ids []string
	for _, g := range allGroups() {
		for _, ind := range g.Indicators {
			ids = append(ids, ind.SeriesID)
		}
	}
	if len(page.Indicators) != len(ids) {
		t.Fatalf("%d indicator rows, want %d", len(page.Indicators), len(ids))
	}
	for i, row := range page.Indicators {
		w := want[ids[i]]
		if row.Name != w[0] {
			t.Errorf("%s: name %q, want %q", ids[i], row.Name, w[0])
		}
		if !strings.Contains(row.Hint, w[1]) {
			t.Errorf("%s: hint %q lacks the English full name %q", ids[i], row.Hint, w[1])
		}
	}
}
