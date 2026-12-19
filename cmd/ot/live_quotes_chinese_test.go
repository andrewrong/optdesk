package main

import (
	"context"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
)

var liveLatin = regexp.MustCompile(`[A-Za-z]`)
var liveHan = regexp.MustCompile(`\p{Han}`)

func requireChinese(t *testing.T, what, text string) {
	t.Helper()
	if text == "" || liveLatin.MatchString(text) || !liveHan.MatchString(text) {
		t.Errorf("%s = %q, want a non-empty Chinese text without Latin letters", what, text)
	}
}

// covers: A2
func TestLiveQuoteNoticesChinese(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	stored := storedRows{{InstrumentID: 100, Slot: "0945", ReceivedAt: time.Date(2026, 11, 11, 14, 45, 0, 0, time.UTC)}}

	r := newLiveRig(t, true, liveItems(1, 3), liveNoon)
	requireChinese(t, "no symbols", r.l.refresh(ctx, nil).Notice)

	r = newLiveRig(t, true, liveItems(1, 3), liveNoon)
	r.l.d.Stored = stored
	requireChinese(t, "fresh", r.l.refresh(ctx, []string{"AAPL"}).Notice)
	r.clk.add(41 * time.Second)
	requireChinese(t, "reused", r.l.refresh(ctx, []string{"AAPL"}).Notice)

	r = newLiveRig(t, false, liveItems(1, 3), liveNoon)
	r.l.d.Stored = stored
	requireChinese(t, "closed with stored", r.l.refresh(ctx, []string{"AAPL"}).Notice)
	r = newLiveRig(t, false, liveItems(1, 3), liveNoon)
	requireChinese(t, "closed without stored", r.l.refresh(ctx, []string{"AAPL"}).Notice)
	requireChinese(t, "state closed", r.l.state(ctx, []string{"AAPL"}).Reason)
	requireChinese(t, "state no symbols", r.l.state(ctx, nil).Reason)
	var off *liveQuotes
	requireChinese(t, "state off", off.state(ctx, []string{"AAPL"}).Reason)

	r = newLiveRig(t, true, nil, liveNoon)
	requireChinese(t, "no plan", r.l.refresh(ctx, []string{"AAPL"}).Notice)

	r = newLiveRig(t, true, liveItems(1, 3), liveNoon)
	r.l.d.Dial = func(context.Context) (broker.Broker, error) { return nil, errors.New("no socket") }
	requireChinese(t, "unreachable", r.l.refresh(ctx, []string{"AAPL"}).Notice)

	r = newLiveRig(t, true, liveItems(1, 3), liveNoon)
	r.l.d.Stored = storedRows{}
	r.brk.err = errors.New("boom")
	requireChinese(t, "all failed", r.l.refresh(ctx, []string{"AAPL"}).Notice)
}
