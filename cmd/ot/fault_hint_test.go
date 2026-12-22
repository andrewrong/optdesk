package main

import (
	"log/slog"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// sampleJobError is the job error of the captured scheduler log of option_ledger.
func sampleJobError(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("testdata/optionledger_scheduler.txt")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`error="([^"]*)"`).FindSubmatch(b)
	if m == nil {
		t.Fatal("no error in the sample log")
	}
	return string(m[1])
}

// ledgerTexts are the texts of one pass for option_ledger, whose first key failed with line. With partial a second
// key succeeded, so the text is that of the error line; without it, that of the job fault.
func ledgerTexts(t *testing.T, line string, partial bool) []string {
	t.Helper()
	a := fkey("optionledger.flex_trade_row", "a")
	keys := []contracts.ExpectedKey{a}
	if partial {
		keys = append(keys, fkey("optionledger.flex_trade_row", "b"))
	}
	r := newFaultRig(keys...)
	r.alert = newFaultAlerter([]contracts.Job{faultJob{id: "option_ledger", keys: keys}}, r.sent, r.sender, slog.New(slog.DiscardHandler))
	r.ops.runs[faultDay] = []store.Run{failedRun("r1", a, "fault", line)}
	r.pass(t)
	return r.sender.Texts()
}

func wantHint(t *testing.T, code string, wants ...string) {
	t.Helper()
	line := sampleJobError(t) + ": flex: flex_error code=" + code
	for _, partial := range []bool{false, true} {
		texts := ledgerTexts(t, line, partial)
		if len(texts) != 1 {
			t.Fatalf("partial=%v: sent %q, want one text", partial, texts)
		}
		_, after, found := strings.Cut(texts[0], line)
		if !found {
			t.Fatalf("partial=%v: text %q lacks the error line", partial, texts[0])
		}
		for _, want := range wants {
			if !strings.Contains(after, want) {
				t.Errorf("partial=%v: text %q lacks %q after the line", partial, texts[0], want)
			}
		}
	}
}

func TestFaultAlertFlexTokenExpiredHint(t *testing.T) {
	// covers: A3
	t.Parallel()
	wantHint(t, "1012", "Flex 令牌已过期", "Client Portal")
}

func TestFaultAlertFlexTokenInvalidHint(t *testing.T) {
	// covers: A4
	t.Parallel()
	wantHint(t, "1015", "Flex 令牌无效")
}

// Other errors keep their text to the character.
func TestFaultAlertNoHintForOtherErrors(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		sampleJobError(t),
		"optionledger: required login main failed: flex: in_progress code=1019",
		"optionledger: required login main failed: not_configured",
	} {
		t.Run(line, func(t *testing.T) {
			t.Parallel()
			head := "option_ledger（数据集 optionledger.flex_trade_row）" + string(faultDay)
			for partial, want := range map[bool]string{
				false: "任务故障：" + head + " 计划的 1 个键全部失败，共 1 个，首个错误：" + line,
				true:  "任务出错：" + head + " 有 1 个键失败，错误：" + line,
			} {
				if got := ledgerTexts(t, line, partial); len(got) != 1 || got[0] != want {
					t.Errorf("partial=%v: sent %q, want %q", partial, got, want)
				}
			}
		})
	}
}
