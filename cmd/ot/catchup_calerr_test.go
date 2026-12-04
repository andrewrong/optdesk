package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/store/completeness"
)

func sessionsOf(cs []completeness.Contract, dataset string) []completeness.ObservationDay {
	for _, c := range cs {
		if c.Dataset == dataset {
			return c.Expected.Calendar.Sessions("2026-11-24", "2026-12-04")
		}
	}
	return nil
}

func TestCatchupCalendarErrorLogged(t *testing.T) {
	t.Parallel()
	// covers: A3
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	cal := &failCal{err: errors.New("session source down")}
	cs, err := catchUpContracts(context.Background(), log, cal, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := sessionsOf(cs, "obs.price_bar"); len(got) != 0 {
		t.Fatalf("sessions %v from a failing calendar", got)
	}
	out := buf.String()
	for _, want := range []string{"level=WARN", "obs.price_bar", "session source down"} {
		if !strings.Contains(out, want) {
			t.Errorf("log %q lacks %q", out, want)
		}
	}
}
