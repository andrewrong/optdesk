package option_boards

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// sampleRow is the real row of testdata/msft_445p_row.txt: an open snapshot of 22:39 (+08) with bid 13.65 and ask 15.3,
// the row blocked by the gate quote with the reason stale_quote.
type sampleRow struct {
	bid, ask, vol, under float64
	receivedAt           time.Time
	blockReason          string
}

func readSample(t *testing.T) sampleRow {
	t.Helper()
	b, err := os.ReadFile("testdata/msft_445p_row.txt")
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	num := func(re string) float64 {
		m := regexp.MustCompile(re).FindStringSubmatch(text)
		if m == nil {
			t.Fatalf("sample has no %s", re)
		}
		v, err := strconv.ParseFloat(m[1], 64)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	open := text[strings.Index(text, "rd.option_open_r1"):]
	m := regexp.MustCompile(`received_at=(\S+ \S+)\+08`).FindStringSubmatch(open)
	if m == nil {
		t.Fatal("sample has no received_at")
	}
	at, err := time.ParseInLocation("2006-01-02 15:04:05", m[1], time.FixedZone("+08", 8*3600))
	if err != nil {
		t.Fatal(err)
	}
	r := regexp.MustCompile(`"reason":"(\w+)"`).FindStringSubmatch(text)
	if r == nil {
		t.Fatal("sample has no block reason")
	}
	return sampleRow{
		bid: num(`open_r1[^\n]*bid=([\d.]+)`), ask: num(`open_r1[^\n]*ask=([\d.]+)`), vol: num(`open_r1[^\n]*volume=([\d.]+)`),
		under: num(`underlying_price=([\d.]+)`), receivedAt: at.UTC(), blockReason: r[1],
	}
}

func snapshotOpen(t *testing.T, id int) contracts.OptionOpen {
	t.Helper()
	s := readSample(t)
	return contracts.OptionOpen{
		InstrumentID: id, Slot: "0945", Status: 1, MarketDataType: 1, Bid: &s.bid, Ask: &s.ask, Volume: &s.vol,
		UnderlyingPrice: &s.under, ReceivedAt: s.receivedAt,
	}
}

func cardOf(t *testing.T, p stockPayload, key string) chosenCard {
	t.Helper()
	for _, c := range p.Cards {
		if c.Key == key {
			return c
		}
	}
	t.Fatalf("no card %s in %+v", key, p.Cards)
	return chosenCard{}
}

func cardText(c chosenCard) string {
	parts := []string{c.Title, c.YieldLine, c.Advice, c.Risk, c.Liquidity}
	for _, l := range c.Ladder {
		parts = append(parts, l.Label, l.Text)
	}
	parts = append(parts, c.Amounts...)
	return strings.Join(parts, "|")
}

func TestStockCardQuoteTimeAndSource(t *testing.T) {
	t.Parallel()
	// covers: A1
	p, _ := stockWithQuotes(t, &fakeOpens{rows: []contracts.OptionOpen{snapshotOpen(t, 101)}})
	snap := cardOf(t, p, "c101")
	if got := snap.Ladder[0].Label; !strings.Contains(got, "开盘快照 22:39（纽约 09:39）") {
		t.Errorf("snapshot bid label = %q, want the snapshot time and source", got)
	}
	if strings.Contains(cardText(snap), "实时") {
		t.Errorf("a snapshot card is not live: %s", cardText(snap))
	}
	eod := cardOf(t, p, "c102")
	if got := eod.Ladder[0].Label; !strings.Contains(got, "收盘 11-09") {
		t.Errorf("close bid label = %q, want 收盘 11-09", got)
	}
}

func blockedStaleRow(t *testing.T) store.Candidate {
	t.Helper()
	return stockRowOf(103, issuerApple, "2026-11-13", 3, "60", "blocked", nil, nil,
		`[{"gate":"quote","status":"block","reason":"`+readSample(t).blockReason+`"},{"gate":"events","status":"pass","reason":""}]`)
}

func TestStockCardBlockedReason(t *testing.T) {
	t.Parallel()
	// covers: A2
	rows := []store.Candidate{stockRowOf(101, issuerApple, "2026-11-13", 3, "65", "ok", new(1), new(1), gatesPass), blockedStaleRow(t)}
	c := stockCfg(stockDay, rows, "AAPL")
	c.Quotes = &fakeOpens{rows: []contracts.OptionOpen{snapshotOpen(t, 103)}}
	p, _ := buildStockPayload(t, c, stockDay)
	blocked := cardOf(t, p, "c103")
	if !strings.Contains(blocked.Advice, "报价过时") {
		t.Errorf("blocked advice = %q, want the reason 报价过时", blocked.Advice)
	}
	if strings.Contains(cardText(blocked), "建议：卖出") {
		t.Errorf("a blocked card must not advise selling: %s", cardText(blocked))
	}
	if ok := cardOf(t, p, "c101"); !strings.HasPrefix(ok.Advice, "建议：卖出") {
		t.Errorf("ok card advice = %q", ok.Advice)
	}
}

func TestStockCardMidAndAdvice(t *testing.T) {
	t.Parallel()
	// covers: A3
	p, _ := stockWithQuotes(t, &fakeOpens{rows: []contracts.OptionOpen{snapshotOpen(t, 101)}})
	snap := cardOf(t, p, "c101")
	if snap.Ladder[1].Label != "mid" || snap.Ladder[1].Text != "14.475" {
		t.Errorf("snapshot mid = %+v, want 14.475", snap.Ladder[1])
	}
	if !strings.Contains(snap.Advice, "开盘快照") || strings.Contains(snap.Advice, "按收盘") {
		t.Errorf("snapshot advice = %q", snap.Advice)
	}
	eod := cardOf(t, p, "c102")
	if eod.Ladder[1].Text != "1.25" {
		t.Errorf("close mid = %q, want 1.25", eod.Ladder[1].Text)
	}
	if !strings.Contains(eod.Advice, "按收盘") {
		t.Errorf("close advice = %q", eod.Advice)
	}
}

func TestStockCardLiquidityDates(t *testing.T) {
	t.Parallel()
	p, _ := stockWithQuotes(t, &fakeOpens{rows: []contracts.OptionOpen{snapshotOpen(t, 101)}})
	if got := cardOf(t, p, "c101").Liquidity; !strings.Contains(got, "成交量 2（开盘快照 11-10）") || !strings.Contains(got, "未平仓量 1200（收盘 11-09）") {
		t.Errorf("snapshot liquidity = %q", got)
	}
	if got := cardOf(t, p, "c102").Liquidity; !strings.Contains(got, "成交量 10（收盘 11-09）") {
		t.Errorf("close liquidity = %q", got)
	}
}

func TestStockTopSpotFromSnapshotIsNotLive(t *testing.T) {
	t.Parallel()
	// covers: A1
	s := readSample(t)
	c := stockCfg(stockDay, stockFixture(), "AAPL")
	c.Quotes = &fakeOpens{rows: []contracts.OptionOpen{snapshotOpen(t, 101)}}
	// the refresh handed back the snapshot's own underlying price, stamped with the page pull time of 23:11:48
	c.LiveSpot = func(string) (LiveSpot, bool) {
		return LiveSpot{Price: strconv.FormatFloat(s.under, 'f', -1, 64), At: time.Date(2026, 11, 10, 15, 11, 48, 0, time.UTC)}, true
	}
	p, _ := buildStockPayload(t, c, stockDay)
	if p.Top.Spot == nil {
		t.Fatal("no top spot")
	}
	got := *p.Top.Spot
	if strings.Contains(got, "实时") || strings.Contains(got, "23:11:48") || !strings.Contains(got, "443.275") ||
		!strings.Contains(got, "开盘快照 22:39（纽约 09:39）") {
		t.Errorf("top spot = %q, want the snapshot time and source, not live", got)
	}
}
