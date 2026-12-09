package core_test

import (
	"context"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/notify"
)

func TestUnfillableListedInGapList(t *testing.T) {
	// covers: A4
	t.Parallel()
	for _, reason := range []string{"window_passed", "outage"} {
		t.Run(reason, func(t *testing.T) {
			t.Parallel()
			r := newRig(t, noon(), notify.Config{})
			g := dsGap("obs.option_open.jp", 0)
			g.Reason = reason
			r.src.SetGaps(g)
			if _, err := r.n.NotifyGaps(context.Background()); err != nil {
				t.Fatal(err)
			}
			sent := r.sender.Texts()
			want := "dataset obs.option_open.jp day 2026-11-06 " + reason
			if len(sent) != 1 || !strings.Contains(sent[0], want) {
				t.Fatalf("sent %q, want one text with %q", sent, want)
			}
		})
	}
}

func TestRealFaultStillAlerts(t *testing.T) {
	t.Parallel()
	r := newRig(t, noon(), notify.Config{})
	g := dsGap("obs.option_open.jp", 0)
	g.ErrorCode, g.ErrorLine = "fault", "option_open: boom"
	r.src.SetGaps(g)
	if n, err := r.n.NotifyGaps(context.Background()); err != nil || n != 1 {
		t.Fatalf("NotifyGaps = %d, %v, want 1 gap sent", n, err)
	}
	if sent := r.sender.Texts(); len(sent) != 1 || !strings.Contains(sent[0], "option_open: boom") {
		t.Fatalf("sent %q, want the fault line", sent)
	}
}
