package core_test

import (
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/notify"
)

// The log of 2026-12-20: a soft loss of 67 seconds (error 1100 repeated, then 1102), the history farm named broken
// by code 2105, another farm ok by code 2106, and farm_broken once the grace of pyside has passed. A pass every two
// minutes sends nothing for the short loss and the history text once.
func TestGatewayReplayPysideLog(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("testdata/pyside-log-2026-12-20.txt")
	if err != nil {
		t.Fatal(err)
	}
	type event struct {
		at   time.Time
		line string
	}
	var events []event
	for line := range strings.Lines(string(raw)) {
		at, err := time.Parse("2006-01-02 15:04:05,000", line[:23])
		if err != nil {
			t.Fatal(err)
		}
		events = append(events, event{at, line})
	}
	farmWord := regexp.MustCompile(`farm=(\w+)`)
	r, clk := connRig(t)
	clk.Advance(events[0].at.Sub(gwSince))
	var lostSince, farmSince time.Time
	broken := false
	for next := 0; clk.Now().Before(events[len(events)-1].at.Add(20 * time.Minute)); clk.Advance(2 * time.Second) {
		for ; next < len(events) && !events[next].at.After(clk.Now()); next++ {
			switch e := events[next]; {
			case strings.Contains(e.line, "Error 1100") && lostSince.IsZero():
				lostSince = e.at
			case strings.Contains(e.line, "Error 1102"):
				lostSince = time.Time{}
			case strings.Contains(e.line, "code=2105"):
				farmSince = e.at
			case strings.Contains(e.line, "farm_broken"):
				if got := farmWord.FindStringSubmatch(e.line)[1]; got != "ushmds" {
					t.Fatalf("broken farm %q", got)
				}
				if len(r.sender.Texts()) != 0 {
					t.Fatalf("sent before farm_broken: %q", r.sender.Texts())
				}
				broken = true
			}
		}
		switch {
		case !lostSince.IsZero():
			r.pass(t, notify.FactOf("main", true, "soft_lost", connFarm(lostSince)))
		case broken:
			r.pass(t, notify.FactOf("main", true, notify.StateFarmBroken,
				[]notify.GatewayFarm{{Name: "apachmds", Up: true}, {Name: "ushmds", Since: farmSince}}))
		default:
			r.pass(t, up)
		}
	}
	if texts := r.sender.Texts(); len(texts) != 1 || !strings.Contains(texts[0], "历史数据服务断开") {
		t.Fatalf("texts = %q, want the history text once", texts)
	}
}
