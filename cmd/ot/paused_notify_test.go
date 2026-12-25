package main

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/notify/core"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/gatewaystate"
)

// memGatewayState keeps one row per gateway by the rule of the store: since moves only when down changes.
type memGatewayState struct {
	mu   sync.Mutex
	rows map[string]gatewaystate.State
}

func (m *memGatewayState) Observe(_ context.Context, alias string, down bool, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r, ok := m.rows[alias]; !ok || r.Down != down {
		m.rows[alias] = gatewaystate.State{Alias: alias, Down: down, Since: at, ObservedAt: at}
	}
	return nil
}

func (*memGatewayState) Close() error { return nil }

func (m *memGatewayState) states(context.Context) ([]gatewaystate.State, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []gatewaystate.State
	for _, r := range m.rows {
		out = append(out, r)
	}
	return out, nil
}

type textSender struct{ texts []string }

func (s *textSender) Send(_ context.Context, text string) error {
	s.texts = append(s.texts, text)
	return nil
}

type memMarks struct {
	store.SentStore
	marks []store.SentMark
}

func (m *memMarks) SentSince(context.Context, contracts.Day) ([]store.SentMark, error) {
	return m.marks, nil
}

func (m *memMarks) MarkSent(_ context.Context, rule string, day contracts.Day) error {
	m.marks = append(m.marks, store.SentMark{RuleID: rule, Day: day})
	return nil
}

func TestBrokerDownAtStartNotifiesOnceAfterTenMinutes(t *testing.T) {
	t.Parallel()
	a, _ := testApp(t, gatewayEnv)
	clk := clockwork.NewFakeClockAt(time.Date(2026, 12, 25, 12, 31, 14, 0, time.UTC)) // the start of the captured log
	a.deps.ext = map[string]any{extGateway: gatewayDeps{
		newHealth: func(context.Context, string, broker.Options) (broker.HealthReader, error) {
			return nil, errors.New("no socket")
		},
		newNotifier: core.NewGateways,
	}}
	sender, state := &textSender{}, &memGatewayState{rows: map[string]gatewaystate.State{}}
	pass := newGatewayPass(a, &memMarks{}, sender, clk, state)
	gp, ok := pass.(*gatewayPass)
	if !ok {
		t.Fatal("no gateway pass")
	}
	gp.states = state.states
	gp.src.entries = gp.src.entries[:1] // one gateway
	for minute := 0; minute <= 30; minute += 2 {
		if _, err := gp.pass(t.Context()); err != nil {
			t.Fatal(err)
		}
		want := 0
		if minute >= 10 {
			want = 1
		}
		if len(sender.texts) != want {
			t.Fatalf("after %d minutes: texts %q, want %d", minute, sender.texts, want)
		}
		clk.Advance(2 * time.Minute)
	}
}
