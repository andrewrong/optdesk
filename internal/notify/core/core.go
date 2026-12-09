package core

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/andrewrong/optdesk/internal/notify"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/jonboulle/clockwork"
)

var backoffSteps = []time.Duration{15 * time.Minute, 30 * time.Minute, 60 * time.Minute}

type notifier struct {
	src    notify.GapSource
	sender notify.Sender
	clock  clockwork.Clock
	zone   *time.Location
	win    window

	mu       sync.Mutex
	failures int                  // failed passes since the last success
	holdTill time.Time            // no send attempt before this time
	known    map[gapKey]store.Gap // reported open gaps of the last read
	pending  map[gapKey]store.Gap // reported gaps that were cleared and not yet told
	told     map[gapKey]bool
}

// New is notify.NewNotifierFunc. It fails only on a bad Config (a unparsable time or no zone).
func New(src notify.GapSource, sender notify.Sender, clock clockwork.Clock, cfg notify.Config) (notify.Notifier, error) {
	if src == nil || sender == nil || clock == nil {
		return nil, errors.New("notify: source, sender and clock are required")
	}
	if cfg.Zone == nil {
		return nil, errors.New("notify: Config.Zone is required")
	}
	from, to := cfg.QuietFrom, cfg.QuietTo
	if from == "" {
		from = notify.DefaultQuietFrom
	}
	if to == "" {
		to = notify.DefaultQuietTo
	}
	w, err := parseWindow(from, to)
	if err != nil {
		return nil, err
	}
	return &notifier{src: src, sender: sender, clock: clock, zone: cfg.Zone, win: w,
		known: map[gapKey]store.Gap{}, pending: map[gapKey]store.Gap{}, told: map[gapKey]bool{}}, nil
}

var _ notify.NewNotifierFunc = New

// NotifyGaps makes one pass; see notify.Notifier.
func (n *notifier) NotifyGaps(ctx context.Context) (int, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	now := n.clock.Now()
	if now.Before(n.holdTill) {
		return 0, nil
	}
	all, err := n.src.OpenGaps(ctx)
	if err != nil {
		return 0, fmt.Errorf("notify: read gaps: %w", err)
	}
	n.track(all)
	var fresh []store.Gap
	for _, g := range all {
		if !g.ClearedAt.IsZero() || !g.ReportedAt.IsZero() {
			continue
		}
		fresh = append(fresh, g)
	}
	if quiet(now, n.zone, n.win) {
		return 0, nil
	}
	reported, err := n.sendGaps(ctx, now, fresh)
	if err != nil {
		return reported, err
	}
	if len(n.pending) > 0 {
		if err := n.sendRecovered(ctx, now); err != nil {
			return reported, err
		}
	}
	return reported, nil
}

func (n *notifier) sendGaps(ctx context.Context, now time.Time, fresh []store.Gap) (int, error) {
	if len(fresh) == 0 {
		return 0, nil
	}
	text, printed := buildText(fresh)
	if err := n.send(ctx, now, text); err != nil {
		return 0, err
	}
	for i, g := range printed {
		if err := n.src.MarkGapReported(ctx, g, now); err != nil {
			return i, fmt.Errorf("notify: mark gap reported: %w", err)
		}
		g.ReportedAt = now
		n.known[keyOf(g)] = g
	}
	return len(printed), nil
}

// sendRecovered tells the cleared reported gaps once; they stay pending when the send fails.
func (n *notifier) sendRecovered(ctx context.Context, now time.Time) error {
	text, keys := n.recoveredText()
	if err := n.send(ctx, now, text); err != nil {
		return err
	}
	for _, k := range keys {
		delete(n.pending, k)
		n.told[k] = true
	}
	return nil
}

// send sends text; a failure holds the next attempt back by the backoff step.
func (n *notifier) send(ctx context.Context, now time.Time, text string) error {
	if err := n.sender.Send(ctx, text); err != nil {
		step := backoffSteps[min(n.failures, len(backoffSteps)-1)]
		n.failures++
		n.holdTill = now.Add(step)
		return err
	}
	n.failures = 0
	n.holdTill = time.Time{}
	return nil
}
