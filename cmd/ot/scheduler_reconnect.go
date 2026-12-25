package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/notify"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/sched"
	"github.com/andrewrong/optdesk/internal/runner/shared"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/jonboulle/clockwork"
)

// reconnectLimit is how long after a lost fence the process goes on trying, and reports itself healthy.
const reconnectLimit = 5 * time.Minute

// attemptTimeout bounds one lock attempt of a reconnect. It is real time: it guards a dial, not the schedule.
const attemptTimeout = 10 * time.Second

// schedProcess is what stays for the whole life of ot scheduler. Everything else is opened by a session, one
// for each time the instance fence is held, and closed with it, so no pool or loop outlives a lost fence.
type schedProcess struct {
	a         *app
	fw        clockwork.Clock
	cfg       runOnceConfig
	health    *healthGate
	sender    notify.Sender
	alertsDSN string
	rules     compute.AlertRules
	exe       *exeIdentity
}

// run runs sessions until one ends for another reason than a lost fence. After a lost fence it takes the fence
// again and starts over. Until reconnectLimit after the loss, a session that fails before its ticker runs is
// tried again too: the database may answer the lock before it answers every store.
func (p *schedProcess) run(ctx context.Context, inst store.InstanceFence, fence store.Fence) error {
	var lostAt time.Time // zero while no reconnect is under way
	for {
		err := p.session(ctx, fence, !lostAt.IsZero(), func(s runner.Scheduler) {
			p.health.running(s)
			if lostAt.IsZero() {
				return
			}
			down := p.fw.Since(lostAt)
			p.a.log.Info(fmt.Sprintf("database lock regained after %d seconds", int(down.Seconds())),
				"component", "ot", "status", "ok", "duration_ms", down.Milliseconds())
			lostAt = time.Time{}
		})
		_ = fence.Close()
		switch {
		case errors.Is(err, sched.ErrFenceLost):
			if lostAt.IsZero() {
				lostAt = p.health.lost()
				p.a.log.Warn("database lock lost: reconnecting", "component", "ot", "status", "reconnecting")
			}
		case err == nil, lostAt.IsZero(), p.fw.Since(lostAt) >= reconnectLimit:
			return err
		default: // a reconnect whose session did not get to run
			p.a.log.Warn("scheduler not started after the reconnect: retrying", "component", "ot", "status", "reconnecting",
				"err", causeText(err))
			p.pause(ctx)
		}
		if fence, err = p.relock(ctx, inst, lostAt); err != nil || fence == nil {
			return err
		}
	}
}

// relock takes the fence again, one attempt every lockEvery until reconnectLimit after lostAt. It returns no
// fence and no error when ctx ends: a stop while reconnecting is an ordered stop. A lock held by another session
// is waited for lockWait, as at the start: after a disconnect the database may not yet have ended the old
// session of this process. No error text holds a DSN.
func (p *schedProcess) relock(ctx context.Context, inst store.InstanceFence, lostAt time.Time) (store.Fence, error) {
	var heldSince time.Time // the first of the attempts in a row that found the lock held
	for ctx.Err() == nil {
		actx, cancel := context.WithTimeout(ctx, attemptTimeout)
		fence, err := inst.TryLock(actx, buildIDOf(version))
		cancel()
		if err == nil {
			return fence, nil
		}
		switch {
		case !fenceHeldElsewhere(err):
			heldSince = time.Time{}
		case heldSince.IsZero():
			heldSince = p.fw.Now()
		case p.fw.Since(heldSince) >= lockWait:
			return nil, fmt.Errorf("scheduler stopped: the lock is still held after %s: is another ot scheduler running?", lockWait)
		}
		if p.fw.Since(lostAt) >= reconnectLimit {
			return nil, fmt.Errorf("scheduler stopped: the database lock was not regained after %s", reconnectLimit)
		}
		p.pause(ctx)
	}
	return nil, nil
}

// pause waits lockEvery of the clock, or until ctx ends.
func (p *schedProcess) pause(ctx context.Context) {
	t := p.fw.NewTimer(lockEvery)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.Chan():
	}
}

// fenceHeldElsewhere reports whether a TryLock failed because another session holds the fence, not because the
// database could not be asked: the error of internal/store/ops then has Held.
func fenceHeldElsewhere(err error) bool {
	var h interface{ Held() bool }
	return errors.As(err, &h) && h.Held()
}

// session opens the stores, closes the runs left behind and ticks until the scheduler stops. A lost fence gives
// sched.ErrFenceLost at whatever stage it happens; running is called once the ticker is about to run. reconnect
// says the rows left running were cut by a lost fence, which is a planned stop and no strike.
func (p *schedProcess) session(ctx context.Context, fence store.Fence, reconnect bool, running func(runner.Scheduler)) error {
	// sctx ends as soon as the fence is lost: it stops the opening and the loops beside the ticker. The ticker
	// gets ctx and watches the fence itself.
	sctx, cancel := context.WithCancelCause(ctx)
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		select {
		case <-fence.Lost():
			p.health.lost()
			cancel(shared.ErrFenceLost)
		case <-sctx.Done():
		}
	}()
	defer func() {
		cancel(nil)
		<-watched
	}()
	lost := func() bool {
		select {
		case <-fence.Lost():
			return true
		default:
			return false
		}
	}
	started := false
	err := withWiring(sctx, p.a, p.a.deps.newClock(), p.cfg, nil, func(w wiring) error {
		if lost() {
			return sched.ErrFenceLost
		}
		why := func() string { return reasonOrderedStop }
		if !reconnect {
			why = func() string { return closeReason(sctx, p.a, p.cfg.runnerDSN) }
		}
		if err := closeRunning(sctx, p.a, p.fw, w.ledger, why); err != nil {
			return err
		}
		return runScheduler(sctx, ctx, p, fence, w, func(s runner.Scheduler) error {
			if lost() {
				return sched.ErrFenceLost
			}
			started = true
			running(s)
			return nil
		})
	})
	// Before the ticker started, any failure of a session whose fence is gone is the lost fence.
	if err != nil && !started && lost() {
		return sched.ErrFenceLost
	}
	return err
}
