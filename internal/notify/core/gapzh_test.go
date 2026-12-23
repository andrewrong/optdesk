package core_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/notify"
	"github.com/andrewrong/optdesk/internal/store"
)

// noticeGaps rebuilds the gaps behind the notice the owner received on 2026-12-23.
func noticeGaps(t *testing.T) []store.Gap {
	t.Helper()
	b, err := os.ReadFile("testdata/missed_work_notice_2026-12-23.txt")
	if err != nil {
		t.Fatal(err)
	}
	var gaps []store.Gap
	for i, l := range strings.Split(strings.TrimSpace(string(b)), "\n")[1:] {
		f := strings.Fields(l) // dataset <id> day <day> <reason> ...
		g := dsGap(f[1], i)
		g.Day, g.Reason = contracts.Day(f[3]), f[4]
		gaps = append(gaps, g)
	}
	return gaps
}

func sentText(t *testing.T, gaps ...store.Gap) string {
	t.Helper()
	r := newRig(t, noon(), notify.Config{})
	r.src.SetGaps(gaps...)
	if _, err := r.n.NotifyGaps(context.Background()); err != nil {
		t.Fatal(err)
	}
	sent := r.sender.Texts()
	if len(sent) != 1 {
		t.Fatalf("sent %d texts, want 1", len(sent))
	}
	return sent[0]
}

func TestGapTextChinese(t *testing.T) {
	// covers: A1
	t.Parallel()
	gaps := noticeGaps(t)
	gaps[4].ErrorLine = "readings: boom"
	want := strings.Join([]string{
		"optdesk：6 项数据没补齐",
		"宏观序列（FRED）（obs.series_point）2026-12-18：已过补取时限仍缺——需要时可在任务控制台补跑",
		"期权候选（candidates.option_candidate）2026-12-22：已过补取时限仍缺——需要时可在任务控制台补跑",
		"期权合约补查（master.option_contract.gap）2026-12-22：已过补取时限仍缺——需要时可在任务控制台补跑",
		"美股期权开盘数据（obs.option_open）2026-12-22：已过补取时限仍缺——需要时可在任务控制台补跑",
		"指标读数（readings.reading）2026-12-22：已过补取时限仍缺；readings: boom——需要时可在任务控制台补跑",
		"K线（obs.price_bar）2026-12-22：已过补取时限仍缺——需要时可在任务控制台补跑",
	}, "\n")
	if got := sentText(t, gaps...); got != want {
		t.Fatalf("text:\n%s\nwant:\n%s", got, want)
	}
}

func TestGapTextUnknownDataset(t *testing.T) {
	// covers: A2
	t.Parallel()
	want := "optdesk：1 项数据没补齐\nobs.bar 2026-11-06：已过补取时限仍缺——需要时可在任务控制台补跑"
	if got := sentText(t, dsGap("obs.bar", 0)); got != want {
		t.Fatalf("text %q, want %q", got, want)
	}
}

func TestGapTextNoActionChinese(t *testing.T) {
	// covers: A3
	t.Parallel()
	const head = "optdesk：1 项数据没补齐\n指标读数（readings.reading）2026-11-06："
	cases := []struct{ reason, want string }{
		{"window_passed", head + "已过时限、无法再补——无需处理"},
		{"outage", head + "数据源停摆、无法再补——无需处理"},
		{"retryable", head + "会自动重试——无需处理"},
	}
	for _, c := range cases {
		t.Run(c.reason, func(t *testing.T) {
			t.Parallel()
			g := dsGap("readings.reading", 0)
			g.Reason = c.reason
			if got := sentText(t, g); got != c.want {
				t.Fatalf("text %q, want %q", got, c.want)
			}
		})
	}
}
