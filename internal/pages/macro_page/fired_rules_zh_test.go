package macro_page

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	ls "github.com/andrewrong/optdesk/internal/compute/liquiditystateapi"
)

func firedSummary(t *testing.T, rule string) string {
	t.Helper()
	s := summaryOf([]ls.Evidence{{Rule: rule, Series: ls.RPONTTLD, Day: "2026-11-12", Value: "0", Threshold: "0", Fired: true}}, "")
	if s == nil {
		return ""
	}
	return *s
}

func TestSummaryFiredRulesChinese(t *testing.T) {
	t.Parallel()
	// covers: A1
	got := firedSummary(t, "ample_srf_zero")
	if strings.Contains(got, "ample_srf_zero") {
		t.Errorf("summary shows the rule id: %q", got)
	}
	if !strings.HasPrefix(got, "\u5df2\u89e6\u53d1\uff1a") || len([]rune(got)) <= len([]rune("\u5df2\u89e6\u53d1\uff1a\u3002")) {
		t.Errorf("summary lacks a Chinese rule text: %q", got)
	}
}

func TestFiredRuleTextsCoverRules(t *testing.T) {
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
	for id := range seen {
		if id == "srf_used" || id == "calendar_seasonal" {
			continue
		}
		got := firedSummary(t, id)
		if strings.Contains(got, id) || !strings.Contains(got, "\u5df2\u89e6\u53d1\uff1a") {
			t.Errorf("rule %s: summary %q", id, got)
		}
	}
}
