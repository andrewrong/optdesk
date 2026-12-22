package main

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/notify/core"
	"github.com/andrewrong/optdesk/internal/notify/notifytest"
	"github.com/andrewrong/optdesk/internal/profile"
	"github.com/jonboulle/clockwork"
)

// The handler is the one of the profile, so that a field its whitelist drops is missing here as in production.
func TestGatewayNoticeLogsDecision(t *testing.T) {
	t.Parallel()
	// covers: A5
	p, err := profile.Load(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	a, _ := testApp(t, gatewayEnv)
	a.log = slog.New(profile.NewLogHandler(p, slog.NewTextHandler(&out, nil)))
	main := &fakeHealth{h: broker.Health{State: "up"}}
	a.deps.ext = map[string]any{extGateway: gatewayDeps{
		newHealth:   fakeDial(map[string]*fakeHealth{"/s/m": main}),
		newNotifier: core.NewGateways,
	}}
	sender := &notifytest.Sender{}
	clk := clockwork.NewFakeClockAt(time.Date(2026, 12, 20, 12, 30, 0, 0, time.UTC))
	g := newGatewayPass(a, &notifytest.SentStore{}, sender, clk, &fakeStateWriter{})
	broken := broker.Health{State: "farm_broken", Farms: []broker.Farm{
		{Name: "ushmds", Since: time.Date(2026, 12, 20, 12, 15, 59, 0, time.UTC)},
	}}
	const wife = `gateway notify component=ot gateway=wife state=no_answer farm="" since="" decision=none`
	const mainBroken = `gateway notify component=ot gateway=main state=farm_broken farm=ushmds since=2026-12-20T12:15:59Z decision=`
	for _, c := range []struct {
		name    string
		h       broker.Health
		sendErr error
		want    string
	}{
		{"up", broker.Health{State: "up"}, nil, `gateway notify component=ot gateway=main state=up farm="" since="" decision=up`},
		{"send fails", broken, errors.New("boom"), mainBroken + "error"},
		{"sent", broken, nil, mainBroken + "sent"},
		{"again", broken, nil, mainBroken + "already_sent"},
		{"recovered", broker.Health{State: "up"}, nil, `gateway notify component=ot gateway=main state=up farm="" since="" decision=sent`},
	} {
		out.Reset()
		main.h = c.h
		sender.SetErr(c.sendErr)
		_, _ = g.pass(t.Context())
		var got []string
		for line := range strings.Lines(out.String()) {
			if _, rest, ok := strings.Cut(line, `level=INFO msg=`); ok {
				got = append(got, strings.Replace(strings.TrimSpace(rest), `"gateway notify"`, "gateway notify", 1))
			}
		}
		if len(got) != 2 || got[0] != c.want || got[1] != wife {
			t.Errorf("%s: info lines %q, want %q and %q", c.name, got, c.want, wife)
		}
	}
}
