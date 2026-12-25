package main

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"
)

// A stock that stops trading: the source has nothing from 12-23 on. After five empty days the pass says so once and
// asks once a week.
func TestFillPassWarnsOnceForLongEmptySubject(t *testing.T) {
	t.Parallel()
	// covers: A6
	w := newFW(t, false, fwKey)
	var logs bytes.Buffer
	w.host.log = slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn}))
	w.store.seed(fwConID, "ibkr", fwDays("2026-12-01", "2026-12-22")...)
	w.source.empty = true

	day := func() {
		w.turn(t, 2)
		w.clk.Advance(24 * time.Hour)
	}
	for range 7 { // five sessions answered empty
		day()
	}
	asked := len(w.requests())
	for range 14 {
		day()
	}
	if got := len(w.requests()) - asked; got != 2 {
		t.Fatalf("%d requests in two weeks, want one a week: %v", got, w.requests())
	}
	warns := 0
	for line := range strings.Lines(logs.String()) {
		if strings.Contains(line, "from=2026-12-23") {
			warns++
			if !strings.Contains(line, "level=WARN") || !strings.Contains(line, "dataset="+barsDataset) ||
				!strings.Contains(line, "subject="+fwKey) {
				t.Fatalf("line %s", line)
			}
		}
	}
	if warns != 1 {
		t.Fatalf("%d warnings, want one:\n%s", warns, logs.String())
	}
}
