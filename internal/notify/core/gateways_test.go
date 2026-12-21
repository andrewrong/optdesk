package core_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/notify"
	"github.com/andrewrong/optdesk/internal/notify/core"
	"github.com/andrewrong/optdesk/internal/notify/notifytest"
	"github.com/jonboulle/clockwork"
)

type gwRig struct {
	sent   *notifytest.SentStore
	sender *notifytest.Sender
	n      notify.GatewayNotifier
}

func newGwRig(t *testing.T) *gwRig {
	t.Helper()
	r := &gwRig{sent: &notifytest.SentStore{}, sender: &notifytest.Sender{}}
	n, err := core.NewGateways(r.sender, r.sent, clockwork.NewFakeClockAt(time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatal(err)
	}
	r.n = n
	return r
}

func (r *gwRig) pass(t *testing.T, facts ...notify.GatewayFact) int {
	t.Helper()
	got, err := r.n.NotifyGateways(context.Background(), facts)
	if err != nil {
		t.Fatalf("NotifyGateways: %v", err)
	}
	return got
}

var gwSince = time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)

func down(since time.Time) notify.GatewayFact {
	return notify.GatewayFact{Gateway: "main", Farm: "usfarm", Since: since, Down: true}
}

// up is what the gateway answered with state up; a gateway that has not answered, or is soft_lost or down, is no fact of "up".
var up = notify.FactOf("main", true, "up", nil)

func TestGatewayOncePerIncident(t *testing.T) {
	t.Parallel()
	r := newGwRig(t)
	r.pass(t, down(gwSince))
	r.pass(t, down(gwSince))
	if got := len(r.sender.Texts()); got != 1 {
		t.Fatalf("two passes on one incident sent %d texts, want 1", got)
	}
	r.pass(t, up)
	r.pass(t, down(gwSince.Add(time.Hour)))
	if got := len(r.sender.Texts()); got != 3 { // incident, recovery, second incident
		t.Fatalf("texts = %d, want 3", got)
	}
}

func TestGatewayRecoveryOnce(t *testing.T) {
	t.Parallel()
	r := newGwRig(t)
	r.pass(t, up)
	if len(r.sender.Texts()) != 0 {
		t.Fatal("recovery without incident sent a text")
	}
	r.pass(t, down(gwSince))
	r.pass(t, up)
	texts := r.sender.Texts()
	if len(texts) != 2 || !strings.Contains(texts[1], "已恢复") {
		t.Fatalf("texts = %v, want incident then recovery", texts)
	}
	r.pass(t, up)
	if got := len(r.sender.Texts()); got != 2 {
		t.Fatalf("second Down:false pass sent; texts = %d", got)
	}
}

func TestGatewayMarkAfterSend(t *testing.T) {
	t.Parallel()
	r := newGwRig(t)
	r.sender.SetErr(errors.New("boom"))
	if _, err := r.n.NotifyGateways(context.Background(), []notify.GatewayFact{down(gwSince)}); err == nil {
		t.Fatal("failed send returned no error")
	}
	if len(r.sent.Marks()) != 0 {
		t.Fatalf("failed send left marks: %v", r.sent.Marks())
	}
	r.sender.SetErr(nil)
	if got := r.pass(t, down(gwSince)); got != 1 {
		t.Fatalf("next pass sent %d, want 1", got)
	}
	if len(r.sent.Marks()) != 1 {
		t.Fatalf("marks = %v, want 1", r.sent.Marks())
	}
}

func TestGatewayText(t *testing.T) {
	t.Parallel()
	r := newGwRig(t)
	r.pass(t, down(gwSince))
	text := r.sender.Texts()[0]
	for _, want := range []string{"main", "重新登录"} {
		if !strings.Contains(text, want) {
			t.Errorf("text %q lacks %q", text, want)
		}
	}
	if strings.ContainsAny(text, "0123456789") {
		t.Errorf("text %q holds digits (account id or port)", text)
	}
}

func TestGatewayZeroSinceOncePerIncident(t *testing.T) {
	t.Parallel()
	r := newGwRig(t)
	f := notify.FactOf("main", true, "farm_broken", nil) // farm_broken, no down farm listed
	r.pass(t, f)
	r.pass(t, f)
	if got := len(r.sender.Texts()); got != 1 {
		t.Fatalf("one incident sent %d texts, want 1", got)
	}
}

func TestGatewayOldIncidentOncePerIncident(t *testing.T) {
	t.Parallel()
	r := newGwRig(t)
	f := down(gwSince.AddDate(0, 0, -45))
	r.pass(t, f)
	r.pass(t, f)
	if got := len(r.sender.Texts()); got != 1 {
		t.Fatalf("one old incident sent %d texts, want 1", got)
	}
}

func TestGatewayZeroSinceRecovery(t *testing.T) {
	t.Parallel()
	r := newGwRig(t)
	r.pass(t, notify.FactOf("main", true, notify.StateFarmBroken, nil))
	r.pass(t, up)
	texts := r.sender.Texts()
	if len(texts) != 2 || !strings.Contains(texts[1], "已恢复") {
		t.Fatalf("texts = %v, want incident then recovery", texts)
	}
}

func TestGatewayOldIncidentRecovery(t *testing.T) {
	t.Parallel()
	r := newGwRig(t)
	r.pass(t, down(gwSince.AddDate(0, 0, -45)))
	r.pass(t, up)
	if got := len(r.sender.Texts()); got != 2 {
		t.Fatalf("texts = %d, want incident then recovery", got)
	}
}

func TestGatewayHistoryHangMessage(t *testing.T) {
	t.Parallel()
	// covers: A4
	r := newGwRig(t)
	farms := []notify.GatewayFarm{{Name: "ushmds", Up: false, Since: gwSince}}
	r.pass(t, notify.FactOf("main", true, "farm_broken", farms))
	texts := r.sender.Texts()
	if len(texts) != 1 {
		t.Fatalf("texts = %v, want one", texts)
	}
	for _, want := range []string{"main", "历史数据", "报价不受影响", "重启 IB Gateway"} {
		if !strings.Contains(texts[0], want) {
			t.Errorf("text %q lacks %q", texts[0], want)
		}
	}
	if strings.ContainsAny(texts[0], "0123456789") {
		t.Errorf("text %q holds digits (account id or port)", texts[0])
	}
}

func TestGatewayRecoveryOnlyWhenUp(t *testing.T) {
	t.Parallel()
	// covers: A4
	farms := []notify.GatewayFarm{{Name: "ushmds", Up: false, Since: gwSince}}
	cases := []struct {
		name     string
		answered bool
		state    string
		want     int // texts after the incident and one pass of this reading
	}{
		{"no answer", false, "", 1},
		{"soft_lost", true, "soft_lost", 1},
		{"down", true, "down", 1},
		{"up", true, "up", 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := newGwRig(t)
			r.pass(t, notify.FactOf("main", true, "farm_broken", farms))
			r.pass(t, notify.FactOf("main", c.answered, c.state, nil))
			texts := r.sender.Texts()
			if len(texts) != c.want {
				t.Fatalf("texts = %v, want %d", texts, c.want)
			}
			if c.want == 2 && !strings.Contains(texts[1], "已恢复") {
				t.Fatalf("second text %q is no recovery", texts[1])
			}
		})
	}
	t.Run("recovery waits for up", func(t *testing.T) {
		t.Parallel()
		r := newGwRig(t)
		r.pass(t, notify.FactOf("main", true, "farm_broken", farms))
		r.pass(t, notify.FactOf("main", true, "soft_lost", nil))
		r.pass(t, notify.FactOf("main", true, "up", nil))
		if got := len(r.sender.Texts()); got != 2 {
			t.Fatalf("texts = %d, want incident and one recovery", got)
		}
	})
}

func TestGatewayHistoryTextSaysRestart(t *testing.T) {
	// covers: A3
	t.Parallel()
	r := newGwRig(t)
	f := notify.FactOf("main", true, "farm_broken", []notify.GatewayFarm{{Name: "ushmds", Up: false, Since: gwSince}})
	r.pass(t, f)
	r.pass(t, f)
	want := "optdesk: 网关 main 的历史数据服务断开了，报价不受影响。网关界面看起来正常，需要重启 IB Gateway；恢复后会自动补数据。"
	texts := r.sender.Texts()
	if len(texts) != 1 || texts[0] != want {
		t.Fatalf("texts = %q, want once %q", texts, want)
	}
}
