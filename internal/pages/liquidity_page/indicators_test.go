package liquidity_page

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
)

type indicatorDoc struct {
	Name   string  `json:"name"`
	Code   string  `json:"code"`
	Value  string  `json:"value"`
	Day    *string `json:"day"`
	Change string  `json:"change"`
	Spark  [][]any `json:"spark"`
}

type indicatorsPage struct {
	Indicators []indicatorDoc `json:"indicators"`
}

func buildIndicators(t *testing.T, r fakeReader) ([]byte, []indicatorDoc) {
	t.Helper()
	in := fixtureInput()
	in.Reader = r
	b, err := Build(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	var d indicatorsPage
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	return b, d.Indicators
}

func byCode(rows []indicatorDoc, code string) (indicatorDoc, bool) {
	for _, r := range rows {
		if r.Code == code {
			return r, true
		}
	}
	return indicatorDoc{}, false
}

// covers: A1
func TestIndicatorsListAllSeries(t *testing.T) {
	t.Parallel()
	_, rows := buildIndicators(t, fixtureReader())
	want := []string{
		"WRBWFRBL", "WALCL", "WDTGAL", "WLRRAL", "WLRRAFOIAL", "WLFN", "TLAACBW027SBOG", "RRPONTSYD",
		"SOFR", "IORB", "RPONTTLD", "BAMLH0A0HYM2", "BAA10Y", "VIXCLS", "NFCI", "STLFSI4",
	}
	if len(rows) != len(want) {
		t.Fatalf("rows = %d, want %d", len(rows), len(want))
	}
	for i, c := range want {
		if rows[i].Code != c || rows[i].Name == "" || rows[i].Value == "" || rows[i].Day == nil {
			t.Fatalf("row %d = %+v, want code %s with name, value and day", i, rows[i], c)
		}
	}
	checks := map[string][2]string{
		"WRBWFRBL": {"29,195 亿美元", fxWed},
		"SOFR":     {"4.18%", fxWed},
		"NFCI":     {"-0.50", fxWed},
	}
	for c, w := range checks {
		r, _ := byCode(rows, c)
		if r.Value != w[0] || *r.Day != w[1] {
			t.Errorf("%s = %q on %v, want %q on %s", c, r.Value, r.Day, w[0], w[1])
		}
	}
	if r, _ := byCode(rows, "VIXCLS"); len(r.Spark) < 50 {
		t.Errorf("VIXCLS spark has %d points, want a year", len(r.Spark))
	}
}

func seq(id string, unit contracts.SeriesUnit, days []string, vals ...float64) []contracts.SeriesPoint {
	var out []contracts.SeriesPoint
	for i, v := range vals {
		out = append(out, pt(id, days[i], days[i], v, unit, "present"))
	}
	return out
}

// covers: A2
func TestIndicatorChangeBasis(t *testing.T) {
	t.Parallel()
	biz := []string{"2026-12-07", "2026-12-08", "2026-12-09", "2026-12-10", "2026-12-11", "2026-12-14", "2026-12-15"}
	wed := []string{"2026-11-25", "2026-12-02", "2026-12-09"}
	r := fakeReader{
		"VIXCLS":   seq("VIXCLS", "index_points", biz, 10, 11, 12, 13, 14, 15, 16),
		"RPONTTLD": seq("RPONTTLD", "ccy_amount", biz[:5], 1, 2, 3, 4, 5),
		"WALCL":    seq("WALCL", "ccy_amount", wed, 6.0e12, 6.5e12, 6.4e12),
	}
	_, rows := buildIndicators(t, r)
	vix, _ := byCode(rows, "VIXCLS")
	if !strings.Contains(vix.Change, "+5.00") || !strings.Contains(vix.Change, "较 5 个观测日前") {
		t.Errorf("daily change = %q, want +5.00 against 5 observation days back", vix.Change)
	}
	walcl, _ := byCode(rows, "WALCL")
	if !strings.Contains(walcl.Change, "-1,000 亿美元") || !strings.Contains(walcl.Change, "较上一个观测值") {
		t.Errorf("weekly change = %q, want -1,000 亿美元 against the previous value", walcl.Change)
	}
	if rp, _ := byCode(rows, "RPONTTLD"); rp.Change != "" {
		t.Errorf("series with 5 observations has change %q, want none", rp.Change)
	}
}

// covers: A3
func TestIndicatorWithoutData(t *testing.T) {
	t.Parallel()
	b, rows := buildIndicators(t, fakeReader{})
	if len(rows) != 16 {
		t.Fatalf("rows = %d, want 16", len(rows))
	}
	for _, r := range rows {
		if r.Value != "暂无数据" || r.Day != nil || r.Change != "" {
			t.Errorf("row %+v, want 暂无数据 without day and change", r)
		}
	}
	validate(t, b)
}

// covers: A4
func TestIndicatorsMatchSchema(t *testing.T) {
	t.Parallel()
	b, rows := buildIndicators(t, fixtureReader())
	if len(rows) != 16 {
		t.Fatalf("rows = %d, want 16", len(rows))
	}
	validate(t, b)
	var d struct {
		Hero      json.RawMessage `json:"hero"`
		Questions json.RawMessage `json:"questions"`
	}
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	nfci, _ := byCode(rows, "NFCI")
	st, _ := byCode(rows, "STLFSI4")
	for _, s := range []string{string(d.Hero), string(d.Questions)} {
		for _, w := range []string{"NFCI", "STLFSI4", nfci.Name, st.Name} {
			if w == "" || strings.Contains(s, w) {
				t.Errorf("hero or questions hold %q", w)
			}
		}
	}
}
