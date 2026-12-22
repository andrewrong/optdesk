package main

import (
	"context"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/notify"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/jonboulle/clockwork"
)

// signalGateways is a notify.GatewayNotifier that signals every call.
type signalGateways struct{ calls chan struct{} }

func (s signalGateways) NotifyGateways(context.Context, []notify.GatewayFact) (int, error) {
	s.calls <- struct{}{}
	return 0, nil
}

// The fake scheduler is never ticked: its loop is as busy as in a long reconcile or sync, and calls no tick hook.
func TestGatewayNoticeLoopRunsWhileTickBusy(t *testing.T) {
	t.Parallel()
	// covers: A1
	r := newSchedRig(t, fullEnv+"OT_GATEWAY_SOCKETS=main=/s/m\n")
	rec := signalGateways{calls: make(chan struct{}, 16)}
	if r.a.deps.ext == nil {
		r.a.deps.ext = map[string]any{}
	}
	r.a.deps.ext[extGateway] = gatewayDeps{
		newHealth: fakeDial(map[string]*fakeHealth{"/s/m": {h: broker.Health{State: "up"}}}),
		newNotifier: func(notify.Sender, store.SentStore, clockwork.Clock) (notify.GatewayNotifier, error) {
			return rec, nil
		},
	}
	done := r.start()
	r.waitStarted(t, done)
	guard, cancel := context.WithTimeout(t.Context(), 10*time.Second) // only ends a failing test
	defer cancel()
	wait := func(what string) {
		t.Helper()
		select {
		case <-rec.calls:
		case <-guard.Done():
			t.Fatalf("no gateway check %s", what)
		}
	}
	wait("at start")
	r.fw.Advance(2 * time.Minute)
	wait("after 2 minutes")
	r.fw.Advance(2 * time.Minute)
	wait("after 4 minutes")
	if err := r.stop(t, done); err != nil {
		t.Fatal(err)
	}
}
