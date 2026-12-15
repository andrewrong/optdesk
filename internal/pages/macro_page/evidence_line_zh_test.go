package macro_page

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	ls "github.com/andrewrong/optdesk/internal/compute/liquiditystateapi"
)

func TestEvidenceLineChinese(t *testing.T) {
	t.Parallel()
	// covers: A1
	got := evidenceLine(ls.Evidence{Rule: "ample_srf_zero", Series: ls.RPONTTLD, Day: "12-10",
		Value: "3000000", Threshold: "1000000000", Fired: true})
	for _, want := range []string{"300\u4e07\u7f8e\u5143", "10\u4ebf\u7f8e\u5143", "\u89e6\u53d1"} {
		if !strings.Contains(got, want) {
			t.Errorf("line %q lacks %q", got, want)
		}
	}
	for _, bad := range []string{"ample_srf_zero", "RPONTTLD"} {
		if strings.Contains(got, bad) {
			t.Errorf("line %q contains %q", got, bad)
		}
	}
}

func TestEvidenceLineUnits(t *testing.T) {
	t.Parallel()
	cases := []struct {
		e    ls.Evidence
		want []string
	}{
		{ls.Evidence{Rule: "ample_rrp_positive", Series: ls.RRPONTSYD, Day: "12-10", Value: "2645000000", Threshold: "50000000000"},
			[]string{"26\u4ebf\u7f8e\u5143", "500\u4ebf\u7f8e" +
				"\u5143", "\u672a\u89e6\u53d1"}},
		{ls.Evidence{Rule: "srf_above", Series: ls.RPONTTLD, Day: "12-10", Value: "1500000000000", Threshold: "1000000000"}, []string{"1.50\u4e07\u4ebf" +
			"\u7f8e\u5143"}},
		{ls.Evidence{Rule: "spread_above", Series: ls.SpreadName, Day: "12-10", Value: "2.5", Threshold: "1"}, []string{"2.5bp", "1bp"}},
		{ls.Evidence{Rule: "dff_above_iorb", Series: ls.DFF, Day: "12-10", Value: "4.33", Threshold: "4.4"}, []string{"4.33%", "4.4%"}},
	}
	for _, c := range cases {
		got := evidenceLine(c.e)
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: line %q lacks %q", c.e.Rule, got, w)
			}
		}
	}
}

func TestEvidenceLineNoRawIDs(t *testing.T) {
	t.Parallel()
	// covers: A2
	files, err := filepath.Glob("../../compute/liquiditystate/*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no rule sources: %v", err)
	}
	re := regexp.MustCompile(`Rule: *"([a-z_]+)"`)
	seen := map[string]bool{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			seen[m[1]] = true
		}
	}
	if len(seen) < 10 {
		t.Fatalf("found too few rule ids: %v", seen)
	}
	series := []string{ls.SOFR, ls.IORB, ls.DFF, ls.RPONTTLD, ls.RRPONTSYD, ls.SpreadName, ls.DFEDTARU}
	for id := range seen {
		for _, s := range series {
			got := evidenceLine(ls.Evidence{Rule: id, Series: s, Day: "12-10", Value: "3000000", Threshold: "1000000000", Fired: true})
			for _, bad := range append([]string{id}, series...) {
				if strings.Contains(strings.ReplaceAll(got, "SOFR \u9ad8\u4e8e IORB", ""), bad) && bad != "SOFR" && bad != "IORB" {
					t.Errorf("rule %s series %s: line %q contains %q", id, s, got, bad)
				}
			}
		}
	}
}
