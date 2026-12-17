package structures_page_test

import (
	"strings"
	"testing"
)

func TestOpenCandidateReasonZh(t *testing.T) {
	t.Parallel()
	// covers: A3
	for code, want := range map[string]string{
		"wide_spread":       "买卖价差过宽",
		"low_open_interest": "持仓量太低",
		"stale_quote":       "报价过期",
		"some_new_code":     "some_new_code", // unknown codes stay as stored
	} {
		gates := `[{"gate":"quote","status":"block","reason":"` + code + `"}]`
		txt := textOf(t, openCandidatesOf(t, "2026-11-09", shortPut310("blocked", gates)))
		if !strings.Contains(txt, want) {
			t.Errorf("%s: text %q lacks %q", code, txt, want)
		}
		if want != code && strings.Contains(txt, code) {
			t.Errorf("%s: text %q shows the code", code, txt)
		}
	}
}
