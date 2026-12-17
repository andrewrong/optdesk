package household_page_test

import "testing"

func TestCashAfterMarginAccountRow(t *testing.T) {
	t.Parallel()
	// covers: A1
	for _, src := range []string{"real", "estimate"} {
		m, b := marginRig(src, true).build(t)
		validate(t, b)
		ca := blockRows(m, "cash_after")
		if len(ca) != 2 {
			t.Fatalf("%s: rows = %v", src, ca)
		}
		if got := rowText(ca[1]); got != "保证金占用 38.6% → 行权后 72.0%" {
			t.Errorf("%s: wife amount text = %q", src, got)
		}
		if got := rowText(ca[0]); got != "$32,000.00" {
			t.Errorf("%s: cash account amount = %q", src, got)
		}
		if tt := totalTexts(m, "cash_after"); len(tt) != 1 || tt[0] != "$32,000.00" {
			t.Errorf("%s: totals = %v", src, tt)
		}
		labels, _ := block(m, "cash_after")["total_labels"].([]any)
		if len(labels) != 1 || labels[0] != "仅现金账户" {
			t.Errorf("%s: total_labels = %v", src, labels)
		}
	}
}
