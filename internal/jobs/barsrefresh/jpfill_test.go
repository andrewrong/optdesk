package barsrefresh

import (
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/sources"
)

var jpEntry = jobs.WatchEntry{Issuer: "cik:2", Market: "JP", Contract: broker.Contract{
	SecType: "STK", Symbol: "4063", Exchange: "TSEJ", Currency: "JPY", ConID: 102,
}}

func TestJpFillFromIbkr(t *testing.T) {
	t.Parallel()
	missing := []sources.RefBar{ybAdj("2026-11-06", "10.0000", "9.0000")} // no bar of 2026-11-09
	t.Run("jpy stock is filled from ibkr as an ibkr trades row", func(t *testing.T) {
		t.Parallel()
		h := &fakeHistory{answer: fixed(mkbar("2026-11-06", "10.0000"), mkbar("2026-11-09", "11.0000"))}
		st := &memBars{}
		j, _ := buildFB(t, closed, fakeCal{}, h, st, &fakeBarSource{fn: answerFrom(missing)}, jpEntry)
		if res := j.Run(context.Background(), runDay, keysOf("cik:2")); res.Err != nil {
			t.Fatal(res.Err)
		}
		var got *contracts.PriceBar
		for _, r := range rowsOf(st, 102, basisTrades) {
			if r.SessionDay.Format(dayLayout) == "2026-11-09" {
				got = &r
			}
		}
		if got == nil || got.Source != sourceIbkr || got.Close != "11.0000" || got.Currency != "JPY" {
			t.Fatalf("row of the run day %+v", got)
		}
		if n := len(rowsOf(st, 102, basisAdjusted)); n != 1 {
			t.Fatalf("no adjusted row may come from ibkr: %d", n)
		}
	})
	t.Run("usd stock is not filled from ibkr", func(t *testing.T) {
		t.Parallel()
		st := &memBars{}
		j, _ := buildFB(t, closed, fakeCal{}, historyThatFails(t), st, &fakeBarSource{fn: answerFrom(missing)}, entry("cik:1", "AAA", 101))
		res := j.Run(context.Background(), runDay, keysOf("cik:1"))
		if res.Err == nil || res.Err.Kind() != contracts.Retryable {
			t.Fatalf("err %v", res.Err)
		}
	})
	t.Run("jpy stock with a NaN row of the day is filled from ibkr", func(t *testing.T) {
		t.Parallel()
		nan := ybAdj("2026-11-09", "11.0000", "10.0000")
		nan.Open = ""
		h := &fakeHistory{answer: fixed(mkbar("2026-11-06", "10.0000"), mkbar("2026-11-09", "11.0000"))}
		st := &memBars{}
		j, _ := buildFB(t, closed, fakeCal{}, h, st, &fakeBarSource{fn: answerFrom(append(missing, nan))}, jpEntry)
		if res := j.Run(context.Background(), runDay, keysOf("cik:2")); res.Err != nil {
			t.Fatal(res.Err)
		}
		found := false
		for _, r := range rowsOf(st, 102, basisTrades) {
			if r.SessionDay.Format(dayLayout) == "2026-11-09" && r.Source == sourceIbkr {
				found = true
			}
		}
		if !found {
			t.Fatalf("no ibkr row of the run day: %+v", st.rows)
		}
	})
	t.Run("no ibkr call when yfinance has the day", func(t *testing.T) {
		t.Parallel()
		full := append(missing, ybAdj("2026-11-09", "11.0000", "10.0000"))
		j, _ := buildFB(t, closed, fakeCal{}, historyThatFails(t), &memBars{}, &fakeBarSource{fn: answerFrom(full)}, jpEntry)
		if res := j.Run(context.Background(), runDay, keysOf("cik:2")); res.Err != nil {
			t.Fatal(res.Err)
		}
	})
}

func TestNoMixedAdjustment(t *testing.T) {
	t.Parallel()
	missing := []sources.RefBar{ybAdj("2026-11-06", "10.0000", "9.0000")}
	tests := []struct {
		name   string
		ib     []broker.Bar
		reason string
	}{
		{"close differs on the common day", []broker.Bar{mkbar("2026-11-06", "5.0000"), mkbar("2026-11-09", "5.5000")}, "adjustment basis differs"},
		{"no common day to check", []broker.Bar{mkbar("2026-11-09", "11.0000")}, "no day in common"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			st := &memBars{}
			buf := &syncBuf{}
			j, _ := buildFB(t, closed, fakeCal{}, &fakeHistory{answer: fixed(tc.ib...)}, st, &fakeBarSource{fn: answerFrom(missing)}, jpEntry)
			j.log = newTestLog(buf)
			res := j.Run(context.Background(), runDay, keysOf("cik:2"))
			if res.Err == nil || res.Err.Kind() != contracts.Retryable || !strings.Contains(res.Err.Error(), tc.reason) {
				t.Fatalf("err %v", res.Err)
			}
			for _, r := range rowsOf(st, 102, basisTrades) {
				if r.SessionDay.Format(dayLayout) == "2026-11-09" {
					t.Fatalf("a row of the run day was written: %+v", r)
				}
			}
			if !strings.Contains(buf.String(), tc.reason) {
				t.Fatalf("gap reason not logged: %s", buf.String())
			}
		})
	}
}

func TestMissingTargetDayWarn(t *testing.T) {
	t.Parallel()
	nan := ybAdj("2026-11-09", "11.0000", "10.0000")
	nan.Open = ""
	tests := []struct {
		name   string
		entry  jobs.WatchEntry
		key    string
		bars   []sources.RefBar
		reason string
	}{
		{"absent bar", entry("cik:1", "AAA", 101), "cik:1", []sources.RefBar{ybAdj("2026-11-06", "10.0000", "9.0000")}, "has no bar of the day"},
		{"dropped NaN row", entry("cik:1", "AAA", 101), "cik:1", []sources.RefBar{ybAdj("2026-11-06", "10.0000", "9.0000"), nan}, "NaN row dropped"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			j, buf := buildFB(t, closed, fakeCal{}, historyThatFails(t), &memBars{}, &fakeBarSource{fn: answerFrom(tc.bars)}, tc.entry)
			j.Run(context.Background(), runDay, keysOf(tc.key))
			var line string
			for l := range strings.SplitSeq(buf.String(), "\n") {
				if strings.Contains(l, "target day missing") {
					line = l
				}
			}
			for _, want := range []string{"level=WARN", "symbol=AAA", "day=2026-11-09", tc.reason} {
				if !strings.Contains(line, want) {
					t.Fatalf("WARN line lacks %q: %q", want, line)
				}
			}
		})
	}
}

func newTestLog(w *syncBuf) *slog.Logger { return slog.New(slog.NewTextHandler(w, nil)) }
