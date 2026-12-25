package main

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/store/dividend"
)

// countedDivStore counts its own Close.
type countedDivStore struct {
	dividend.Store
	closed *atomic.Int32
}

func (s countedDivStore) Close() error { s.closed.Add(1); return nil }

// A rebuild that ends without an enabled job (the broker is gone again) closes what it opened at once, not at the
// end of the process: the probe repeats it every 30 seconds.
func TestRebuildThatStaysPausedClosesWhatItOpened(t *testing.T) {
	t.Parallel()
	d := newDivRig(t)
	var opened, closed atomic.Int32
	d.a.deps.openDividend = func(context.Context, string) (dividend.Store, error) {
		opened.Add(1)
		return countedDivStore{closed: &closed}, nil
	}
	d.a.deps.newReference = func(context.Context, string, broker.Options) (broker.ReferenceClient, error) {
		return nil, errors.New("gone again")
	}
	var extra closerSet
	f := jobFactory{d: d.a.deps, clk: fakeClock{}}
	f.list, f.held = d.list, noNamesHeld
	jc := jobCtx{cfg: runOnceConfig{eventsDSN: "events-dsn"}, f: &f, extra: &extra}
	rebuild := rebuilder(d.a, jc, f)
	for range 3 {
		_, reason, err := rebuild(t.Context(), jobDividendCapture, fakeBrk{n: new(atomic.Int32)})
		if err != nil || reason != reasonBrokerDown {
			t.Fatalf("rebuild: reason %q, err %v", reason, err)
		}
	}
	if opened.Load() != 3 || closed.Load() != 3 {
		t.Fatalf("opened %d stores, closed %d", opened.Load(), closed.Load())
	}
}

func noNamesHeld(context.Context) (map[string]bool, error) { return map[string]bool{}, nil }
