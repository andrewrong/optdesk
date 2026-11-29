package optionopen

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/stretchr/testify/require"
)

// refuseOSI refuses, with err, the call whose osi identifier contains frag.
func refuseOSI(frag string, err error) func(store.Identifier, []store.Identifier) error {
	return func(_ store.Identifier, extra []store.Identifier) error {
		for _, e := range extra {
			if e.Scheme == "osi" && strings.Contains(e.Value, frag) {
				return err
			}
		}
		return nil
	}
}

func TestResolveSkipsAPermanentlyRefusedContract(t *testing.T) {
	t.Parallel()
	r := newRig(chainOf("ZZTEST", 990, 1010, expiry30))
	r.inst.refuse = refuseOSI("C00100000", newErr(contracts.Permanent, "osi names another conid"))
	res := r.run(t, NewResolve, ResolveOptions{}, "ZZTEST")
	require.Nil(t, res.Err)
	require.Greater(t, len(r.brk.asked), 1)
	require.Equal(t, len(r.brk.asked)-1, r.opts.puts, "every contract but the refused one is stored")
	last := r.logs[len(r.logs)-1]
	require.Contains(t, last, "refused=1")
	require.Contains(t, last, "run_err=none")
	var seen bool
	for _, l := range r.logs {
		seen = seen || strings.Contains(l, "osi=ZZTEST261210C00100000")
	}
	require.True(t, seen, "the refused osi is logged: %q", r.logs)
}

func TestResolveRetryableOrUntypedStoreErrorEndsTheKey(t *testing.T) {
	t.Parallel()
	for name, err := range map[string]error{
		"retryable": newErr(contracts.Retryable, "store busy"),
		"untyped":   errors.New("plain failure"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRig(chainOf("ZZTEST", 990, 1010, expiry30))
			r.inst.refuse = refuseOSI("", err)
			res := r.run(t, NewResolve, ResolveOptions{}, "ZZTEST")
			require.NotNil(t, res.Err)
			require.Equal(t, 0, r.opts.puts)
			if name == "retryable" {
				require.Equal(t, contracts.Retryable, res.Err.Kind())
			}
		})
	}
}

func listRefusedRun(t *testing.T, err error) (*lrig, contracts.JobResult) {
	t.Helper()
	g := newLRig(t, "AAA")
	g.offs["AAA"] = []int{29}
	g.lst.list = func(_ int, _ string, _ contracts.Day, class string) ([]broker.Contract, error) {
		return g.lst.sample(class, "", "100", "105"), nil
	}
	g.ins.refuse = refuseOSI("C00100000", err)
	return g, g.run(g.job(nil))
}

func TestListSkipsAPermanentlyRefusedContract(t *testing.T) {
	t.Parallel()
	g, res := listRefusedRun(t, newErr(contracts.Permanent, "osi names another conid"))
	require.Nil(t, res.Err)
	refs, _ := g.opts.ListOptions(context.Background(), g.id("AAA"))
	require.Len(t, refs, 3, "four contracts, the refused one has no row")
	for _, ref := range refs {
		require.False(t, ref.Strike == "100" && ref.Right == "C")
	}
	var seen bool
	for _, l := range g.logs {
		seen = seen || strings.Contains(l, "C00100000") || strings.Contains(l, "refused=1")
	}
	require.True(t, seen, "%q", g.logs)
}

func TestListRetryableOrUntypedStoreErrorEndsTheKey(t *testing.T) {
	t.Parallel()
	for name, err := range map[string]error{
		"retryable": newErr(contracts.Retryable, "store busy"),
		"untyped":   errors.New("plain failure"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g, res := listRefusedRun(t, err)
			require.NotNil(t, res.Err)
			refs, _ := g.opts.ListOptions(context.Background(), g.id("AAA"))
			require.Less(t, len(refs), 3)
		})
	}
}
