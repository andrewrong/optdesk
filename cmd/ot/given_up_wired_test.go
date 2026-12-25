package main

import (
	"context"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/notify"
	"github.com/andrewrong/optdesk/internal/store"
)

type chanSender chan string

func (s chanSender) Send(_ context.Context, text string) error {
	s <- text
	return nil
}

// The scheduler says the given up items with the reader of the runner line, the marks and the Telegram sender.
func TestGivenUpItemNotifiedOnceByScheduler(t *testing.T) {
	t.Parallel()
	// covers: A1
	if depsOf[givenUpDeps](newDeps(), extGivenUp).open == nil {
		t.Fatal("no production reader")
	}
	r := newSchedRig(t, fullEnv)
	texts := make(chanSender, 10)
	r.a.deps.newTelegramSender = func(string, string, notify.TelegramOptions) (notify.Sender, error) { return texts, nil }
	r.a.deps.openSent = func(context.Context, string) (store.SentStore, error) { return &memSent{}, nil }
	var dsn string
	r.a.deps.ext = map[string]any{extGivenUp: givenUpDeps{open: func(_ context.Context, got string) (givenUpReader, error) {
		dsn = got
		return guItems([]contracts.Day{"2026-12-22"}), nil
	}}}

	done := r.start()
	r.waitStarted(t, done)
	var text string
	select {
	case text = <-texts:
	case <-t.Context().Done():
		t.Fatal("no message")
	}
	if err := r.stop(t, done); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(text, "2026-12-22") || dsn != "run-dsn" {
		t.Fatalf("message %q over %q", text, dsn)
	}
}
