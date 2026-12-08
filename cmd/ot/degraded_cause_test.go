package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/broker"
)

const causeSecret = "s3cretpw"

// errCause is an open failure whose text holds a DSN with a password.
var errCause = errors.New("dial postgres" + "://ot:" + causeSecret + "@" + "dbhost/ot failed: refused")

func failingOpenApp() (*app, *bytes.Buffer) {
	var buf bytes.Buffer
	a := &app{log: slog.New(slog.NewTextHandler(&buf, nil))}
	a.deps.openJobRun = func(context.Context, string) (jobRunStore, error) { return nil, errCause }
	return a, &buf
}

func wantCause(t *testing.T, logs string) {
	t.Helper()
	if !strings.Contains(logs, "err=") || !strings.Contains(logs, "refused") {
		t.Fatalf("log lacks the err attribute with the cause: %q", logs)
	}
	if strings.Contains(logs, causeSecret) {
		t.Fatalf("log holds the password in clear: %q", logs)
	}
}

// covers: A1
func TestJobConsoleFailureLogsCause(t *testing.T) {
	t.Parallel()
	a, buf := failingOpenApp()
	if got := openJobRunReader(t.Context(), a, "dsn", func(io.Closer, error) bool { return true }); got != nil {
		t.Fatalf("reader = %v, want nil", got)
	}
	wantCause(t, buf.String())
}

// covers: A2
func TestSchedulerJobFailureLogsCause(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	p, _ := gatewayPassOf(t, broker.Health{State: "up"}, &fakeStateWriter{err: errCause}, clockwork.NewFakeClock())
	p.(*gatewayPass).log = slog.New(slog.NewTextHandler(&buf, nil))
	if _, err := p.pass(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "class=") {
		t.Fatalf("log lost the class: %q", buf.String())
	}
	wantCause(t, buf.String())
}

// covers: A3
func TestFredWireFailureLogsCause(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	a := &app{log: slog.New(slog.NewTextHandler(&buf, nil))}
	a.deps.openJobRun = func(context.Context, string) (jobRunStore, error) { return nil, errCause }
	jc := &jobCtx{cfg: runOnceConfig{runnerDSN: "postgres" + "://ot:" + causeSecret + "@" + "localhost:notaport/ot"}, extra: &closerSet{}}
	if got := openFredObservations(t.Context(), a, jc); got != nil {
		t.Fatalf("store = %v, want nil", got)
	}
	logs := buf.String()
	if !strings.Contains(logs, "err=") || strings.Contains(logs, causeSecret) {
		t.Fatalf("log lacks a redacted err attribute: %q", logs)
	}
}

// covers: A4
func TestDegradedPathLogRedactsDSN(t *testing.T) {
	t.Parallel()
	a, buf := failingOpenApp()
	a.deps.openSessionDay = nil
	_, release := startJobRuns(t.Context(), a, "dsn", clockwork.NewFakeClock())
	release()
	if !strings.Contains(buf.String(), "[redacted]") || strings.Contains(buf.String(), causeSecret) {
		t.Fatalf("log not redacted: %q", buf.String())
	}
}
