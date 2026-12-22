package core_test

import (
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/notify"
)

func TestGatewayFactPicksOldestDownFarm(t *testing.T) {
	t.Parallel()
	// covers: A3
	farms := []notify.GatewayFarm{ // by name, as pyside lists them; the second has been down longest
		{Name: "apachmds", Since: gwSince.Add(time.Minute)},
		{Name: "ushmds", Since: gwSince},
		{Name: "usopt", Since: gwSince.Add(2 * time.Minute)},
		{Name: "usfarm", Up: true, Since: gwSince.Add(-time.Hour)},
	}
	f := notify.FactOf("main", true, notify.StateFarmBroken, farms)
	want := notify.GatewayFact{Gateway: "main", Farm: "ushmds", Since: gwSince, Down: true}
	if f != want {
		t.Fatalf("fact = %+v, want %+v", f, want)
	}
	r := newGwRig(t)
	r.pass(t, f)
	r.pass(t, f)
	if texts := r.sender.Texts(); len(texts) != 1 {
		t.Fatalf("one outage sent %q, want one text", texts)
	}
}
