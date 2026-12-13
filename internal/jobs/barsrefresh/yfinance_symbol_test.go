package barsrefresh

import (
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/sources"
)

// symBook is a con id book that also keeps sym_yfinance values.
type symBook struct {
	conBook
	syms map[string]string // "<type>:<name>" -> sym_yfinance
}

func (s *symBook) SchemeIdentifier(_ context.Context, typ, name, scheme string) (string, bool, error) {
	if scheme != "sym_yfinance" {
		return "", false, nil
	}
	v, ok := s.syms[typ+":"+name]
	return v, ok, nil
}

func runYF(t *testing.T, syms map[string]string) (*fakeBarSource, string) {
	t.Helper()
	book := &symBook{ids: map[string]int64{"stock:AAA": 101}, syms: syms}
	h := historyThatFails(t)
	src := &fakeBarSource{fn: answerFrom([]sources.RefBar{ybAdj("2026-11-09", "11.0000", "10.0000")})}
	j, err := newJob(&fakeBroker{listed: true}, h, book, &memBars{}, &memBars{}, []jobs.WatchEntry{entry("cik:1", "AAA", 101)}, atClock{closed})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := WithFallback(j, src, fakeCal{}); err != nil {
		t.Fatal(err)
	}
	buf := &syncBuf{}
	j.(*job).log = slog.New(slog.NewTextHandler(buf, nil))
	j.Run(context.Background(), runDay, keysOf("cik:1"))
	return src, buf.String()
}

// covers: A1
func TestSourceIdentifiersFromTableYFinance(t *testing.T) {
	t.Parallel()
	t.Run("the table's sym_yfinance is the symbol asked", func(t *testing.T) {
		t.Parallel()
		src, _ := runYF(t, map[string]string{"stock:AAA": "AAA-TBL"})
		if len(src.calls) == 0 || src.calls[0].Pairs[0].Symbol != "AAA-TBL" {
			t.Fatalf("calls %+v", src.calls)
		}
	})
	t.Run("no row: nothing is asked and the reason is logged", func(t *testing.T) {
		t.Parallel()
		src, logs := runYF(t, map[string]string{})
		if len(src.calls) != 0 || !strings.Contains(logs, "sym_yfinance") {
			t.Fatalf("calls %+v logs %q", src.calls, logs)
		}
	})
}
