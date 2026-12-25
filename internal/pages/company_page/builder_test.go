package company_page_test

import (
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/cashvalue"
	"github.com/andrewrong/optdesk/internal/compute/cashvalueapi"
)

func TestCompanyChooser(t *testing.T) {
	// covers: A8
	t.Parallel()
	for name, key := range map[string]string{"no company": "", "unknown company": "US:NOPE"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in := input(t, "141.83")
			in.Key = key
			d := build(t, in)
			if d.Company != nil || d.Summary != nil {
				t.Fatalf("a company is shown: %+v", d)
			}
			if len(d.Choices) != 3 || d.Choices[0].Path != "/company?c=US%3ANVDA" || d.Choices[0].Label != "英伟达 NVDA" {
				t.Fatalf("choices %+v", d.Choices)
			}
			if len(d.Gaps) != 1 || !strings.Contains(d.Gaps[0].Text, "选") {
				t.Fatalf("gaps %+v", d.Gaps)
			}
		})
	}
}

func TestCompanyConclusionPerZone(t *testing.T) {
	// covers: A2
	t.Parallel()
	for _, tc := range []struct{ name, close, tag, sentence string }{
		{"buy zone", "100", "进了买入区", "价格进了买入区，已经比买入区上沿 113 低 12%。"},
		{"between buy and fair", "120", "接近买入区", "价格还没进买入区，也没到合理区：要再跌 6% 到 113 才进区。"},
		{"fair", "141.83", "价格合理", "价格合理，但还没便宜到你的买入区：要再跌 20% 到 113 才进区。"},
		{"above fair", "180", "价格偏贵", "价格偏贵，高过你的合理区，还没到减仓线：要再跌 37% 到 113 才进区。"},
		{"trim", "200", "过了减仓线", "价格过了减仓线：要再跌 43% 到 113 才进区。"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			d := build(t, input(t, tc.close))
			if d.sentence() != tc.sentence || d.tags() != tc.tag {
				t.Fatalf("%q %q", d.tags(), d.sentence())
			}
		})
	}
}

func TestCompanyWithoutValuation(t *testing.T) {
	// covers: A3
	t.Parallel()
	in := input(t, "141.83")
	in.Valuation = fakeValuation{}
	d := build(t, in)
	if d.Summary == nil || d.Price == nil {
		t.Fatalf("no blocks: %+v", d)
	}
	if d.sentence() != "还没有估值，不能判断贵不贵。" {
		t.Fatalf("sentence %q", d.sentence())
	}
	if d.Price.Chart != nil || d.Price.Reason == "" {
		t.Fatalf("price block %+v", d.Price)
	}
	if d.Header.PriceText != "收盘 141.83 美元，12 月 24 日" {
		t.Errorf("header %q", d.Header.PriceText)
	}
	if len(d.Health.Aspects) != 5 || len(d.Cash.Rows) != 4 || len(d.Quarters.Bars) != 6 || len(d.Sources.Lines) == 0 {
		t.Fatalf("other blocks: %d aspects, %d cash rows, %d bars", len(d.Health.Aspects), len(d.Cash.Rows), len(d.Quarters.Bars))
	}
}

func TestCompanyValuationStaleTag(t *testing.T) {
	// covers: A4
	t.Parallel()
	in := input(t, "141.83")
	in.Filings = fakeFilings("2026-12-09")
	d := build(t, in)
	want := "价格合理，但还没便宜到你的买入区：要再跌 20% 到 113 才进区。12 月 9 日出了新财报，11 月 10 日定的估值还没更新。"
	if d.sentence() != want || d.tags() != "价格合理,估值待复核" {
		t.Fatalf("%q %q", d.tags(), d.sentence())
	}
	// filed within the days a company takes to file after its results: not stale
	if d := build(t, input(t, "141.83")); d.tags() != "价格合理" {
		t.Fatalf("fresh valuation tagged %q", d.tags())
	}
}

// neutral is the cash calculator with its neutral value replaced.
func neutral(value string) cashvalueapi.ComputeFunc {
	return func(in cashvalueapi.Input) cashvalueapi.Result {
		r := cashvalue.Compute(in)
		r.Neutral.Value = value
		return r
	}
}

func TestCompanyCashValueGapNote(t *testing.T) {
	// covers: A5
	t.Parallel()
	// V 100 at R 1.00 gives a fair price of exactly 100.
	st := state("100")
	st.RVersion.RUS = "1"
	for _, tc := range []struct {
		neutral, start string
		advised        bool
	}{
		{"130", "按现金流算，中性价值 130，比你的合理价 100 高 30%。", true},
		{"70", "按现金流算，中性价值 70，比你的合理价 100 低 30%。", true},
		{"80", "按现金流算，中性价值 80，比你的合理价 100 低 20%。", false},
		{"79.9", "按现金流算，中性价值 80，比你的合理价 100 低 20%。", true},
		{"110", "按现金流算，中性价值 110，比你的合理价 100 高 10%。", false},
	} {
		t.Run(tc.neutral, func(t *testing.T) {
			t.Parallel()
			in := input(t, "141.83")
			in.Valuation, in.Cash = fakeValuation{st}, neutral(tc.neutral)
			d := build(t, in)
			if !strings.HasPrefix(d.Cash.Sentence, tc.start) || strings.Contains(d.Cash.Sentence, "建议复核") != tc.advised {
				t.Fatalf("%q", d.Cash.Sentence)
			}
		})
	}
}
