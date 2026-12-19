package datacheck

import (
	"context"
	"os"
	"strings"
	"testing"
)

func oldQuoteText(t *testing.T, q []DatasetQuality) string {
	t.Helper()
	ann := &fakeAnn{}
	j := reportJob(t, okCells(), q, nil, ann, &memLog{})
	if r := j.Run(context.Background(), reportDay, nil); r.Err != nil {
		t.Fatal(r.Err)
	}
	return ann.texts[0]
}

// Counts of rd.option_eod_r1 USD, 2026-12-14 (real sample, testdata/old_quote_counts): 1782 of 10632 rows.
func TestReportListsOldQuotes(t *testing.T) {
	t.Parallel()
	// covers: A1
	raw, err := os.ReadFile("testdata/old_quote_counts.txt")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "12-14 1782/10632") {
		t.Fatal("the sample no longer holds the 12-14 option_eod counts")
	}
	q := []DatasetQuality{{Dataset: "option_eod", Rows: 10632, Instruments: 10632, OldRows: 1782}}
	text := oldQuoteText(t, q)
	if !strings.Contains(text, "option_eod 旧报价 1782/10632") {
		t.Errorf("report lacks the old quote line:\n%s", text)
	}
}

// 0945 slot of option_open on 12-14: 10 of 3121 rows is 0.3%, under the 1% threshold.
func TestReportOmitsFewOldQuotes(t *testing.T) {
	t.Parallel()
	// covers: A2
	q := []DatasetQuality{{Dataset: "option_open", Rows: 3121, Instruments: 3121, OldRows: 10}}
	text := oldQuoteText(t, q)
	if strings.Contains(text, "旧报价") {
		t.Errorf("old quotes under the threshold are listed:\n%s", text)
	}
}
