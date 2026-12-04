package optionopen

import (
	"context"
	"strconv"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// batchResolver is a fakeResolver that also lists the contracts of one expiry, class and side, the way the
// broker client does. omit leaves a contract out of the answers.
type batchResolver struct {
	*fakeResolver
	mu    sync.Mutex
	reqs  []listReq
	omit  func(strike, right string) bool
	conID int64
}

func (b *batchResolver) ListContracts(_ context.Context, u broker.Contract, expiry contracts.Day, right, class string) ([]broker.Contract, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reqs = append(b.reqs, listReq{u: u, expiry: expiry, right: right, class: class})
	var out []broker.Contract
	for _, ch := range b.chains {
		if ch.TradingClass != class {
			continue
		}
		for _, s := range ch.Strikes {
			if b.omit != nil && b.omit(s, right) {
				continue
			}
			b.conID++
			out = append(out, broker.Contract{SecType: "OPT", Symbol: u.Symbol, Expiry: string(expiry), Right: right, Strike: s,
				Multiplier: ch.Multiplier, TradingClass: class, Exchange: ch.Exchange, Currency: u.Currency, ConID: 5000 + b.conID})
		}
	}
	return out, nil
}

func (b *batchResolver) groups() map[string]int {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := map[string]int{}
	for _, r := range b.reqs {
		out[string(r.expiry)+"|"+r.right+"|"+r.class]++
	}
	return out
}

func newBatchRig(chains ...broker.Chain) (*rig, *batchResolver) {
	r := newRig(chains...)
	b := &batchResolver{fakeResolver: r.brk}
	return r, b
}

func (r *rig) runWith(t *testing.T, b broker.Broker, build func(ResolveDeps, ResolveOptions) (contracts.Job, error), watch ...string) contracts.JobResult {
	t.Helper()
	d := r.deps(watch...)
	d.Broker = b
	j, err := build(d, ResolveOptions{})
	require.NoError(t, err)
	keys, _, err := j.Plan(context.Background(), runDay)
	require.NoError(t, err)
	return j.Run(context.Background(), runDay, keys)
}

func TestResolveAsksPerExpiryBatchFirst(t *testing.T) {
	t.Parallel()
	// covers: A1
	r, b := newBatchRig(oneChain())
	res := r.runWith(t, b, NewResolve, "AAPL")
	require.NoError(t, res.Err)
	require.NotEmpty(t, b.reqs, "the evening resolve lists the contracts of the expiry")
	for g, n := range b.groups() {
		require.Equal(t, 1, n, "group %s is asked once", g)
	}
	for _, q := range b.reqs {
		require.Equal(t, contracts.Day("2026-12-10"), q.expiry)
		require.Equal(t, "AAPL", q.u.Symbol)
		require.Contains(t, []string{"C", "P"}, q.right)
	}
	require.Empty(t, r.brk.asked, "every contract of the band was in the answers: no single request")
	require.Positive(t, r.opts.puts, "the answered contracts are stored")
	byConID := 0
	for k := range r.inst.ids {
		if len(k) > 11 && k[:11] == "ibkr_conid:" {
			if n, _ := strconv.Atoi(k[11:]); n > 5000 {
				byConID++
			}
		}
	}
	require.Positive(t, byConID, "the instruments carry the con ids of the answers")
}

func TestResolveFallsBackToSingleForMissing(t *testing.T) {
	t.Parallel()
	// covers: A2
	r, b := newBatchRig(oneChain())
	b.omit = func(strike, right string) bool { return strike == "99.5" && right == "P" }
	res := r.runWith(t, b, NewResolve, "AAPL")
	require.NoError(t, res.Err)
	require.Len(t, r.brk.asked, 1, "only the contract missing from the answers is asked singly")
	got := r.brk.asked[0]
	require.Equal(t, "99.5", got.Strike)
	require.Equal(t, "P", got.Right)
}

func TestResolveJpAsksPerExpiryBatchFirst(t *testing.T) {
	t.Parallel()
	// covers: A6
	ch := chainOf("7203", 990, 1010, expiry30)
	ch.Exchange = "OSE.JPN"
	r, b := newBatchRig(ch)
	r.brk.chains = []broker.Chain{ch}
	d := r.deps()
	d.Watch = jpWatch("7203")
	d.Broker = b
	j, err := NewResolveJP(d, ResolveOptions{})
	require.NoError(t, err)
	keys, _, err := j.Plan(context.Background(), runDay)
	require.NoError(t, err)
	res := j.Run(context.Background(), runDay, keys)
	require.NoError(t, res.Err)
	require.NotEmpty(t, b.reqs, "the JP resolve lists the contracts of the expiry")
	for g, n := range b.groups() {
		require.Equal(t, 1, n, "group %s is asked once", g)
	}
	require.Empty(t, r.brk.asked)
	require.Positive(t, r.opts.puts)
}
