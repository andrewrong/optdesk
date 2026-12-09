package core_test

import (
	"context"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/notify"
)

func TestGapAlertCarriesErrorLine(t *testing.T) {
	// covers: A3
	t.Parallel()
	r := newRig(t, noon(), notify.Config{})
	g := dsGap("fx.rate", 0)
	g.ErrorCode, g.ErrorLine = "fault", `symbol "USD.JPY" of a JPY instrument has a dot`
	plain := dsGap("obs.bar", 1)
	r.src.SetGaps(g, plain)
	if _, err := r.n.NotifyGaps(context.Background()); err != nil {
		t.Fatal(err)
	}
	sent := r.sender.Texts()
	if len(sent) != 1 {
		t.Fatalf("sent %d texts, want 1", len(sent))
	}
	want := "dataset fx.rate day 2026-11-06 expired: symbol \"USD.JPY\" of a JPY instrument has a dot"
	if !strings.Contains(sent[0], want) {
		t.Fatalf("text %q lacks %q", sent[0], want)
	}
	if !strings.Contains(sent[0], "dataset obs.bar day 2026-11-06 expired\n") && !strings.HasSuffix(sent[0], "dataset obs.bar day 2026-11-06 expired") {
		t.Fatalf("a gap without an error line must print unchanged: %q", sent[0])
	}
}
