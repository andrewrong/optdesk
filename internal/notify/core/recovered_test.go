package core_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/notify"
	"github.com/andrewrong/optdesk/internal/notify/core"
	"github.com/andrewrong/optdesk/internal/store"
)

func reportedGap() store.Gap {
	g := dsGap("fx_intraday", 0)
	g.Day = "2026-12-04"
	g.ReportedAt = noon().Add(-time.Hour)
	return g
}

func pass(t *testing.T, r *rig) {
	t.Helper()
	if _, err := r.n.NotifyGaps(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestClearedGapSendsRecoveredOnce(t *testing.T) {
	// covers: A3
	t.Parallel()
	r := newRig(t, noon(), notify.Config{})
	g := reportedGap()
	r.src.SetGaps(g)
	pass(t, r)
	if n := len(r.sender.Texts()); n != 0 {
		t.Fatalf("an open reported gap sent %d texts", n)
	}
	g.ClearedAt = noon()
	r.src.SetGaps(g)
	pass(t, r)
	pass(t, r)
	sent := r.sender.Texts()
	if len(sent) != 1 {
		t.Fatalf("sent %q, want exactly one recovered text", sent)
	}
	if strings.Contains(sent[0], "\n") || !strings.Contains(sent[0], "fx_intraday") || !strings.Contains(sent[0], "2026-12-04") {
		t.Fatalf("text %q must be one line naming dataset and day", sent[0])
	}
}

func TestClearedBeforeReportedSendsNothing(t *testing.T) {
	t.Parallel()
	r := newRig(t, noon(), notify.Config{})
	g := dsGap("fx_intraday", 0)
	g.ClearedAt = noon()
	r.src.SetGaps(g)
	pass(t, r)
	pass(t, r)
	if sent := r.sender.Texts(); len(sent) != 0 {
		t.Fatalf("sent %q, want nothing", sent)
	}
}

func TestRecoveredNotRepeatedOnNextPass(t *testing.T) {
	// covers: A4
	t.Parallel()
	r := newRig(t, noon(), notify.Config{})
	g := reportedGap()
	g.ClearedAt = noon()
	r.src.SetGaps(g)
	pass(t, r)
	r.clock.Advance(time.Hour)
	pass(t, r)
	if sent := r.sender.Texts(); len(sent) != 1 {
		t.Fatalf("sent %q, want one recovered text over two passes", sent)
	}
}

// ledgerSource behaves like the scheduler ledger: ClearGap hides the gap from OpenGaps.
type ledgerSource struct{ gaps []store.Gap }

func (l *ledgerSource) OpenGaps(context.Context) ([]store.Gap, error) {
	var out []store.Gap
	for _, g := range l.gaps {
		if g.ClearedAt.IsZero() {
			out = append(out, g)
		}
	}
	return out, nil
}

func (l *ledgerSource) MarkGapReported(_ context.Context, g store.Gap, at time.Time) error {
	for i := range l.gaps {
		if l.gaps[i].DatasetID == g.DatasetID && l.gaps[i].Day == g.Day {
			l.gaps[i].ReportedAt = at
		}
	}
	return nil
}

func (l *ledgerSource) ClearGap(_ context.Context, g store.Gap) error {
	for i := range l.gaps {
		if l.gaps[i].DatasetID == g.DatasetID && l.gaps[i].Day == g.Day {
			l.gaps[i].ClearedAt = noon()
		}
	}
	return nil
}

func TestSchedClearGapReachesRecoveredNotice(t *testing.T) {
	// covers: A5
	t.Parallel()
	r := newRig(t, noon(), notify.Config{})
	led := &ledgerSource{gaps: []store.Gap{dsGap("fx_intraday", 0)}}
	led.gaps[0].Day = "2026-12-04"
	n, err := newNotifierOn(t, led, r)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := n.NotifyGaps(ctx); err != nil {
		t.Fatal(err)
	}
	if err := led.ClearGap(ctx, store.Gap{DatasetID: "fx_intraday", Day: "2026-12-04"}); err != nil {
		t.Fatal(err)
	}
	if _, err := n.NotifyGaps(ctx); err != nil {
		t.Fatal(err)
	}
	sent := r.sender.Texts()
	if len(sent) != 2 || !strings.Contains(sent[1], "fx_intraday") || !strings.Contains(sent[1], "2026-12-04") {
		t.Fatalf("sent %q, want the alert then one recovered text", sent)
	}
}

func newNotifierOn(t *testing.T, src notify.GapSource, r *rig) (notify.Notifier, error) {
	t.Helper()
	return core.New(src, r.sender, r.clock, notify.Config{Zone: utc})
}
