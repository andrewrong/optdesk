package core_test

import (
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/notify"
	"github.com/andrewrong/optdesk/internal/notify/core"
	"github.com/andrewrong/optdesk/internal/notify/notifytest"
	"github.com/jonboulle/clockwork"
)

const connText = "optdesk: 网关 main 与 IBKR 的连接已断开超过 10 分钟，报价和历史数据都取不到。请看一下网关窗口；网络恢复后它通常会自己重连。"

// connFarm is the entry the caller adds for a gateway without a connection: the name conn and the time of the loss.
func connFarm(since time.Time) []notify.GatewayFarm {
	return []notify.GatewayFarm{{Name: "conn", Since: since}}
}

func connRig(t *testing.T) (*gwRig, *clockwork.FakeClock) {
	t.Helper()
	clk := clockwork.NewFakeClockAt(gwSince)
	r := &gwRig{sent: &notifytest.SentStore{}, sender: &notifytest.Sender{}}
	n, err := core.NewGateways(r.sender, r.sent, clk)
	if err != nil {
		t.Fatal(err)
	}
	r.n = n
	return r, clk
}

func TestGatewayConnLostTenMinutesNotifies(t *testing.T) {
	t.Parallel()
	// covers: A2
	for _, c := range []struct {
		name     string
		answered bool
		state    string
	}{
		{"soft_lost", true, "soft_lost"},
		{"down", true, "down"},
		{"no answer", false, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r, clk := connRig(t)
			f := notify.FactOf("main", c.answered, c.state, connFarm(gwSince))
			clk.Advance(10*time.Minute - time.Second)
			r.pass(t, f)
			if texts := r.sender.Texts(); len(texts) != 0 {
				t.Fatalf("under 10 minutes sent %q", texts)
			}
			clk.Advance(time.Second)
			r.pass(t, f)
			clk.Advance(2 * time.Minute)
			r.pass(t, f)
			if texts := r.sender.Texts(); len(texts) != 1 || texts[0] != connText {
				t.Fatalf("texts = %q, want once %q", texts, connText)
			}
		})
	}
}

func TestGatewayConnRecoveryNotifiesOnce(t *testing.T) {
	t.Parallel()
	// covers: A4
	r, clk := connRig(t)
	clk.Advance(time.Hour)
	r.pass(t, notify.FactOf("main", true, "soft_lost", connFarm(gwSince)))
	r.pass(t, up)
	r.pass(t, up)
	texts := r.sender.Texts()
	if len(texts) != 2 || texts[0] != connText || texts[1] != "optdesk: 网关 main 已恢复。" {
		t.Fatalf("texts = %q, want the connection text then one recovery", texts)
	}
}
