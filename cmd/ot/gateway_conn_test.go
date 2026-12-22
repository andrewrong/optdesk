package main

import (
	"errors"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/notify/core"
	"github.com/andrewrong/optdesk/internal/notify/notifytest"
	"github.com/andrewrong/optdesk/internal/store/gatewaystate"
	"github.com/jonboulle/clockwork"
)

// The start of a lost connection is the since of the stored gateway state: it survives a restart of the scheduler.
func TestGatewayPassConnSinceFromState(t *testing.T) {
	t.Parallel()
	// covers: A2
	now := time.Date(2026, 12, 21, 3, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name string
		row  gatewaystate.State
		err  error
		want int
	}{
		{"lost 10 minutes", gatewaystate.State{Alias: "main", Down: true, Since: now.Add(-10 * time.Minute)}, nil, 1},
		{"lost 9 minutes", gatewaystate.State{Alias: "main", Down: true, Since: now.Add(-9 * time.Minute)}, nil, 0},
		{"row still says up", gatewaystate.State{Alias: "main", Since: now.Add(-time.Hour)}, nil, 0},
		{"state not readable", gatewaystate.State{}, errors.New("db down"), 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dsn := "postgres://pages/" + t.Name()
			stateReaders.Store(dsn, fakeStateReader{rows: []gatewaystate.State{c.row}, err: c.err})
			a, _ := testApp(t, "OT_GATEWAY_SOCKETS=main=/s/m\nOT_PG_DSN_PAGES="+dsn+"\n")
			a.deps.ext = map[string]any{extGateway: gatewayDeps{
				newHealth:   fakeDial(map[string]*fakeHealth{"/s/m": {h: broker.Health{State: "soft_lost"}}}),
				newNotifier: core.NewGateways,
			}}
			sender := &notifytest.Sender{}
			p := newGatewayPass(a, &notifytest.SentStore{}, sender, clockwork.NewFakeClockAt(now), &fakeStateWriter{})
			if _, err := p.pass(t.Context()); err != nil {
				t.Fatal(err)
			}
			if got := len(sender.Texts()); got != c.want {
				t.Fatalf("texts = %q, want %d", sender.Texts(), c.want)
			}
		})
	}
}
