package optionopen

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// faultCounts reads the ok and planned counts of the batch the scheduler log of 2026-12-22 judged fault: every row of
// its gap was a no_data row with no field and no code (partial=0, unread=0).
func faultCounts(t *testing.T) (ok, planned int) {
	t.Helper()
	line, err := os.ReadFile("testdata/batch-021_fault.txt")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(\d+) of (\d+) planned items ok, under the share 0\.50; ok=\d+ partial=0 unread=0 `).FindStringSubmatch(string(line))
	if m == nil {
		t.Fatalf("no counts in %s", line)
	}
	ok, _ = strconv.Atoi(m[1])
	planned, _ = strconv.Atoi(m[2])
	return ok, planned
}

func wantEnd(t *testing.T, res contracts.JobResult, kind contracts.ErrorKind, text string) {
	t.Helper()
	if res.Err == nil || res.Err.Kind() != kind || !strings.Contains(res.Err.Error(), text) {
		t.Errorf("err %v, want kind %v with %q", res.Err, kind, text)
	}
}

const emptyChanged = "empty rows are new or changed since the stored ones"

func TestUnderShareEmptyRowsRetryable(t *testing.T) {
	// covers: A1
	t.Parallel()
	t.Run("us batch of the log", func(t *testing.T) {
		t.Parallel()
		ok, planned := faultCounts(t)
		s := seed(1, planned)
		b := newFake(100)
		b.opt = okFirst(ok)(b)
		res := runAll(t, newPull(t, s, b))
		wantEnd(t, res, contracts.Retryable, emptyChanged)
		// The retry answers more of the empty contracts but stays under the share: it changed, so once more.
		b.opt = okFirst(ok + 1)(b)
		wantEnd(t, runAll(t, newPull(t, s, b)), contracts.Retryable, emptyChanged)
	})
	t.Run("jp", func(t *testing.T) {
		t.Parallel()
		res := runGapped(t, gappedPlan(30, 30, "2027-01-10"), true, okFirst(5))
		wantEnd(t, res, contracts.Retryable, emptyChanged)
	})
}

func TestUnderShareEmptyRowsUnchangedPermanent(t *testing.T) {
	// covers: A2
	t.Parallel()
	ok, planned := faultCounts(t)
	s := seed(1, planned)
	b := newFake(100)
	b.opt = okFirst(ok)(b)
	wantEnd(t, runAll(t, newPull(t, s, b)), contracts.Retryable, emptyChanged)
	wantEnd(t, runAll(t, newPull(t, s, b)), contracts.Permanent, "the empty rows did not change between attempts")
}

// A gap of NO_QUOTE rows or of rows outside the band is not in the denominator: nothing to retry.
func TestUnderShareNoQuoteAndOutsideUnchanged(t *testing.T) {
	t.Parallel()
	for _, jp := range []bool{false, true} {
		expiry := "2026-12-11"
		if jp {
			expiry = "2027-01-10"
		}
		if res := runGapped(t, gappedPlan(30, 30, expiry), jp, noQuoteFirstOK(12, noQuoteQuote)); res.Err != nil || res.Usable != 12 {
			t.Errorf("jp %v no quote gap: err %v usable %d, want no error with 12 ok", jp, res.Err, res.Usable)
		}
		if res := runGapped(t, gappedPlan(52, 8, expiry), jp, allOK); res.Err != nil || res.Usable != 8 {
			t.Errorf("jp %v outside gap: err %v usable %d, want no error with 8 ok", jp, res.Err, res.Usable)
		}
		res := runGapped(t, gappedPlan(20, 0, "2027-06-11"), jp, allOK)
		wantEnd(t, res, contracts.NoValue, "all outside band")
	}
}
