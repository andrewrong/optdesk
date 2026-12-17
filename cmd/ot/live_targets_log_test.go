package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/store/openquote"
)

type failRefs struct{}

func (failRefs) ListOptions(context.Context, int64) ([]openquote.OptionRef, error) {
	return nil, errors.New("permission denied for schema master")
}

// covers: A3
func TestLiveTargetsErrorLogged(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	clk := &liveClock{t: liveNoon}
	l, err := newLive(liveDeps{
		Clock: clk, Calendar: liveCal{open: true}, Plan: livePlan{liveItems(1, 3)}, Contracts: failRefs{}, Insts: liveInsts{},
		Dial:  func(context.Context) (broker.Broker, error) { return &liveBroker{}, nil },
		After: func(time.Duration) <-chan time.Time { c := make(chan time.Time, 1); c <- time.Time{}; return c },
		Log:   log,
	})
	if err != nil {
		t.Fatal(err)
	}
	a := l.refresh(t.Context(), []string{"AAPL"})
	if a.Notice != "stored quotes shown: the plan could not be read" {
		t.Fatalf("notice %q", a.Notice)
	}
	out := buf.String()
	for _, want := range []string{"permission denied for schema master", "AAPL", "US"} {
		if !strings.Contains(out, want) {
			t.Errorf("log lacks %q: %s", want, out)
		}
	}
}
