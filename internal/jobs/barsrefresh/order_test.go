package barsrefresh

import (
	"context"
	"errors"
	"testing"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/sourceorder"
	"github.com/andrewrong/optdesk/internal/sources"
)

func orderOf(t *testing.T, toml string) sourceorder.Config {
	t.Helper()
	c, err := sourceorder.Parse([]byte(toml), "test")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// covers: A2
func TestFetchOrderFollowsSourceConfig(t *testing.T) {
	t.Parallel()
	bars := []sources.RefBar{ybAdj("2026-11-06", "10.0000", "9.0000"), ybAdj("2026-11-09", "11.0000", "10.0000")}
	t.Run("a stock listed under ibkr only asks IB and never yfinance", func(t *testing.T) {
		t.Parallel()
		h := &fakeHistory{answer: fixed(mkbar("2026-11-09", "50.0000"))}
		src := &fakeBarSource{fn: answerFrom(bars)}
		j, _ := buildFB(t, closed, fakeCal{}, h, &memBars{}, src, entry("cik:1", "AAA", 101))
		if !WithSourceOrder(j, orderOf(t, "[price_bar]\nus_stock = [\"ibkr\"]\n")) {
			t.Fatal("order refused")
		}
		if res := j.Run(context.Background(), runDay, keysOf("cik:1")); res.Err != nil {
			t.Fatal(res.Err)
		}
		if len(src.calls) != 0 || countQueries(h, 101) == 0 {
			t.Fatalf("yfinance calls %+v, IB queries %+v", src.calls, h.queries)
		}
	})
	t.Run("ibkr then yfinance asks yfinance when IB fails", func(t *testing.T) {
		t.Parallel()
		h := &fakeHistory{answer: func(broker.BarQuery) ([]broker.Bar, error) { return nil, errors.New("no data") }}
		src := &fakeBarSource{fn: answerFrom(bars)}
		st := &memBars{}
		j, _ := buildFB(t, closed, fakeCal{}, h, st, src, entry("cik:1", "AAA", 101))
		WithSourceOrder(j, orderOf(t, "[price_bar]\nus_stock = [\"ibkr\", \"yfinance\"]\n"))
		if res := j.Run(context.Background(), runDay, keysOf("cik:1")); res.Err != nil {
			t.Fatal(res.Err)
		}
		if countQueries(h, 101) == 0 || len(src.calls) == 0 {
			t.Fatalf("IB queries %+v, yfinance calls %+v", h.queries, src.calls)
		}
		if got := rowsOf(st, 101, basisTrades); len(got) == 0 {
			t.Fatal("no row from the second source")
		}
	})
	t.Run("an index listed under yfinance has no route and is not asked there", func(t *testing.T) {
		t.Parallel()
		h := &fakeHistory{answer: fixed(mkbar("2026-11-09", "5000.0000"))}
		src := &fakeBarSource{fn: answerFrom(bars)}
		j, _ := buildFB(t, closed, fakeCal{}, h, &memBars{}, src)
		WithSourceOrder(j, orderOf(t, "[price_bar]\nindex = [\"yfinance\", \"ibkr\"]\n"))
		if res := j.Run(context.Background(), runDay, keysOf("index:SPX")); res.Err != nil {
			t.Fatal(res.Err)
		}
		if len(src.calls) != 0 || len(h.queries) == 0 {
			t.Fatalf("yfinance calls %+v, IB queries %+v", src.calls, h.queries)
		}
	})
}
