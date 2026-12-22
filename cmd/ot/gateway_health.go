package main

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/broker/grpcbroker"
	"github.com/andrewrong/optdesk/internal/notify"
	"github.com/andrewrong/optdesk/internal/notify/core"
	"github.com/andrewrong/optdesk/internal/pages/data_health_page"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/gatewaystate"
	"github.com/andrewrong/optdesk/internal/store/gatewaystatepg"
)

// Design: docs/design/gateway-health.md#9-gateway-health-wire.

const (
	// envGatewaySockets is the line of .env that names the gateway sockets: a comma list of alias=socket path, such
	// as main=<path>,wife=<path>. An unset line means no gateway: the page has no gateways array and no pass runs.
	envGatewaySockets = "OT_GATEWAY_SOCKETS"
	// extGateway is the name of the gateway deps in the ext deps.
	extGateway = "gateway_health"
	// gatewayHealthDeadline is the deadline of the whole read of one gateway (dial and Health).
	gatewayHealthDeadline = 2 * time.Second
)

// gatewayDeps are the constructors of the gateway wire, in the ext deps so that wire.go holds nothing of it.
type gatewayDeps struct {
	newHealth   broker.NewHealthFunc
	newNotifier notify.NewGatewayNotifierFunc
}

func init() {
	extDeps[extGateway] = func() any { return gatewayDeps{newHealth: dialHealth, newNotifier: core.NewGateways} }
}

// dialHealth adapts grpcbroker.DialHealth to broker.NewHealthFunc.
func dialHealth(ctx context.Context, socketPath string, o broker.Options) (broker.HealthReader, error) {
	c, err := grpcbroker.DialHealth(ctx, socketPath, o)
	if err != nil {
		return nil, err
	}
	return c, nil
}

// gatewayEntry is one gateway of the line: its alias and the socket of its pyside.
type gatewayEntry struct{ alias, socket string }

// parseGatewaySockets parses the comma list of alias=socket path. An alias is lower-case letters and digits (it is
// part of a mark key, which holds no underscore) and appears once; a socket path stays under maxSocketPath.
func parseGatewaySockets(v string) ([]gatewayEntry, error) {
	bad := fmt.Errorf("%s is not a comma list of alias=socket path", envGatewaySockets)
	var out []gatewayEntry
	for part := range strings.SplitSeq(v, ",") {
		alias, sock, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok || !validGatewayAlias(alias) || sock == "" || len(sock) >= maxSocketPath {
			return nil, bad
		}
		for _, e := range out {
			if e.alias == alias {
				return nil, bad
			}
		}
		out = append(out, gatewayEntry{alias, sock})
	}
	return out, nil
}

func validGatewayAlias(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return false
		}
	}
	return true
}

// gatewayReading is what one gateway answered: Answered is false when the dial or the call failed.
type gatewayReading struct {
	alias    string
	answered bool
	health   broker.Health
}

// gatewaySource reads the health of the configured gateways. It keeps nothing between reads.
type gatewaySource struct {
	entries []gatewayEntry
	dial    broker.NewHealthFunc
}

// gatewaySourceOf reads the line and the deps. It gives an empty source (no gateway) when the line is unset, the
// deps carry no dialer, or the line is malformed (one log line, no value).
func gatewaySourceOf(a *app) (gatewaySource, gatewayDeps) {
	d, ok := a.deps.ext[extGateway].(gatewayDeps)
	if !ok || d.newHealth == nil {
		return gatewaySource{}, d
	}
	env, err := a.envFile()
	if err != nil || env[envGatewaySockets] == "" {
		return gatewaySource{}, d
	}
	entries, err := parseGatewaySockets(env[envGatewaySockets])
	if err != nil {
		a.log.Warn("gateway sockets ignored", "component", "ot", "key", envGatewaySockets, "status", "malformed")
		return gatewaySource{}, d
	}
	return gatewaySource{entries: entries, dial: d.newHealth}, d
}

// read asks every gateway at once, each under its own deadline, and returns the readings in the order of the line.
func (s gatewaySource) read(ctx context.Context) []gatewayReading {
	out := make([]gatewayReading, len(s.entries))
	var wg sync.WaitGroup
	for i, e := range s.entries {
		wg.Go(func() {
			out[i] = s.readOne(ctx, e)
		})
	}
	wg.Wait()
	return out
}

func (s gatewaySource) readOne(ctx context.Context, e gatewayEntry) gatewayReading {
	ctx, cancel := context.WithTimeout(ctx, gatewayHealthDeadline)
	defer cancel()
	r, err := s.dial(ctx, e.socket, broker.Options{})
	if err != nil || r == nil {
		return gatewayReading{alias: e.alias}
	}
	defer func() { _ = r.Close() }()
	h, err := r.Health(ctx)
	if err != nil {
		return gatewayReading{alias: e.alias}
	}
	h.Name = e.alias
	return gatewayReading{alias: e.alias, answered: true, health: h}
}

// pageGateways is the Gateways of the page input: one entry per gateway, by alias. A rule of the verdict is
// the builder's; this copies the fields.
func pageGateways(rs []gatewayReading, since map[string]time.Time) []data_health_page.GatewayInput {
	if len(rs) == 0 {
		return nil
	}
	out := make([]data_health_page.GatewayInput, 0, len(rs))
	for _, r := range rs {
		g := data_health_page.GatewayInput{Name: r.alias, Answered: r.answered, State: r.health.State, Since: since[r.alias]}
		for _, f := range r.health.Farms {
			g.Farms = append(g.Farms, data_health_page.GatewayFarm{Name: f.Name, Up: f.Up})
		}
		out = append(out, g)
	}
	return out
}

// gatewayFacts is one fact per reading, built by notify.FactOf. lost holds, by alias, since when a gateway has had no
// connection.
func gatewayFacts(rs []gatewayReading, lost map[string]time.Time) []notify.GatewayFact {
	out := make([]notify.GatewayFact, 0, len(rs))
	for _, r := range rs {
		farms := make([]notify.GatewayFarm, 0, len(r.health.Farms))
		for _, f := range r.health.Farms {
			farms = append(farms, notify.GatewayFarm{Name: f.Name, Up: f.Up, Since: f.Since})
		}
		if since, ok := lost[r.alias]; ok {
			farms = append(farms, notify.GatewayFarm{Name: notify.FarmConn, Since: since})
		}
		out = append(out, notify.FactOf(r.alias, r.answered, r.health.State, farms))
	}
	return out
}

// gatewayPasser is the gateway pass of the scheduler.
type gatewayPasser interface {
	pass(ctx context.Context) (int, error)
}

// openGatewayWriter opens the state writer of the pass; a package variable so that the tests, which have no
// database, install a fake.
var openGatewayWriter gatewaystate.OpenWriterFunc = gatewaystatepg.OpenWriter

// gatewayPass reads the gateways, records the connection state of each and hands one fact per gateway to the
// notifier, on every call, and logs the decision. The notifier and its marks decide what is sent. The pass keeps only which gateways it
// last saw down, to find a reconnect: a gateway that answers up after it was down calls onReconnect once. w is nil
// when no state is kept; onReconnect is nil when nothing follows a reconnect. The zero state is usable.
type gatewayPass struct {
	src gatewaySource
	n   notify.GatewayNotifier
	w   gatewaystate.Writer
	clk clockwork.Clock
	log *slog.Logger
	// states reads the stored gateway states; nil when they are not read.
	states      func(ctx context.Context) ([]gatewaystate.State, error)
	onReconnect func(ctx context.Context) error
	// onHistoryBack is called once when the history farm of a gateway is back; nil when nothing follows.
	onHistoryBack func(ctx context.Context) error
	// farm is told whether a gateway reports farm_broken on each pass; nil when nothing reads it.
	farm *farmGate

	mu      sync.Mutex
	down    map[string]bool
	history historyWatch
}

func (p *gatewayPass) pass(ctx context.Context) (int, error) {
	rs := p.src.read(ctx)
	var lost []string // the gateways without a connection whose stored state this pass has written
	if p.w == nil {
		p.log.Warn("gateway state skipped: writer not open", "component", "ot", "status", "no_writer")
	} else {
		at := p.clk.Now()
		for _, r := range rs {
			down := data_health_page.ConnectionLost(r.answered, r.health.State)
			if err := p.w.Observe(ctx, r.alias, down, at); err != nil {
				p.log.Warn("gateway state not written", "component", "ot", "status", "failed", "class", errorClass(err), "err", causeText(err))
			} else if down {
				lost = append(lost, r.alias)
			}
		}
	}
	if p.farm != nil {
		p.farm.set(farmBrokenIn(rs))
	}
	if p.reconnected(rs) && p.onReconnect != nil {
		if err := p.onReconnect(ctx); err != nil {
			p.log.Warn("account re-capture after reconnect failed", "component", "ot", "status", "failed", "class", errorClass(err), "err", causeText(err))
		}
	}
	if p.historyBack(rs) && p.onHistoryBack != nil {
		if err := p.onHistoryBack(ctx); err != nil {
			p.log.Warn("history gap request after recovery failed", "component", "ot", "status", "failed", "class", errorClass(err), "err", causeText(err))
		}
	}
	return p.tell(ctx, rs, p.lostSince(ctx, lost))
}

// lostSince gives, for each of the aliases, the since of its stored state. A failed read gives nothing: the pass
// then says nothing of a lost connection.
func (p *gatewayPass) lostSince(ctx context.Context, aliases []string) map[string]time.Time {
	if len(aliases) == 0 || p.states == nil {
		return nil
	}
	rows, err := p.states(ctx)
	if err != nil {
		p.log.Warn("gateway state not read", "component", "ot", "status", "failed", "class", errorClass(err), "err", causeText(err))
		return nil
	}
	out := map[string]time.Time{}
	for _, s := range rows {
		if s.Down && slices.Contains(aliases, s.Alias) {
			out[s.Alias] = s.Since
		}
	}
	return out
}

// tell hands the notifier one fact at a time, so that what became of each gateway is known, and logs one line per
// gateway. It returns the number of texts sent and the first error.
func (p *gatewayPass) tell(ctx context.Context, rs []gatewayReading, lost map[string]time.Time) (int, error) {
	total := 0
	var first error
	for i, f := range gatewayFacts(rs, lost) {
		n, err := p.n.NotifyGateways(ctx, []notify.GatewayFact{f})
		total += n
		if first == nil {
			first = err
		}
		state, since := rs[i].health.State, ""
		if !rs[i].answered {
			state = "no_answer"
		}
		if !f.Since.IsZero() {
			since = f.Since.UTC().Format(time.RFC3339)
		}
		waiting := f.Farm == notify.FarmConn && p.clk.Since(f.Since) < notify.ConnGrace
		p.log.Info("gateway notify", "component", "ot", "gateway", f.Gateway, "state", state,
			"farm", f.Farm, "since", since, "decision", noticeDecision(f, waiting, n, err))
	}
	return total, first
}

// noticeDecision names what the pass did with one fact: n texts were sent, err is what the notifier returned and
// waiting is true for a lost connection still under its grace.
func noticeDecision(f notify.GatewayFact, waiting bool, n int, err error) string {
	switch {
	case err != nil:
		return "error"
	case n > 0:
		return "sent"
	case f.Up:
		return "up"
	case f.Down && !waiting:
		return "already_sent"
	}
	return "none"
}

// farmBrokenIn reports whether some gateway that answered is in state farm_broken.
func farmBrokenIn(rs []gatewayReading) bool {
	for _, r := range rs {
		if r.answered && r.health.State == notify.StateFarmBroken {
			return true
		}
	}
	return false
}

func (p *gatewayPass) historyBack(rs []gatewayReading) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.history.back(rs)
}

// reconnected updates which gateways are down and reports whether one of them has come back up.
func (p *gatewayPass) reconnected(rs []gatewayReading) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.down == nil {
		p.down = map[string]bool{}
	}
	back := false
	for _, r := range rs {
		switch {
		case !r.answered || r.health.State == "down":
			p.down[r.alias] = true
		case r.health.State == "up":
			back = back || p.down[r.alias]
			p.down[r.alias] = false
		}
	}
	return back
}

// newGatewayPass builds the pass over the sent store, the sender and the state writer (nil: no state kept). It is
// nil (no pass) when no gateway is configured, the deps carry no constructor, or the build fails (one log line, no
// error text).
func newGatewayPass(a *app, sent store.SentStore, s notify.Sender, clk clockwork.Clock, w gatewaystate.Writer) gatewayPasser {
	src, d := gatewaySourceOf(a)
	if len(src.entries) == 0 || d.newNotifier == nil {
		return nil
	}
	n, err := d.newNotifier(s, sent, clk)
	if err != nil {
		a.log.Warn("gateway notifier not built", "component", "ot", "status", "failed")
		return nil
	}
	states := func(ctx context.Context) ([]gatewaystate.State, error) { return gatewayStates(ctx, a) }
	return &gatewayPass{src: src, n: n, w: w, clk: clk, log: a.log, states: states}
}

// wireReconnect makes a gateway that comes back up trigger the account catch-up check of the console host, and a
// history farm that comes back request the gap days of the history jobs; a pass that is not
// a gatewayPass, or a nil host, is left as it is.
func wireReconnect(g gatewayPasser, host *consoleHost) {
	if gp, ok := g.(*gatewayPass); ok && host != nil {
		gp.onReconnect = host.recaptureAccountToday
		gp.onHistoryBack = host.recoverHistoryGaps
	}
}
