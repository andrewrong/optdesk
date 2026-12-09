package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
)

type failingGatewayPass struct{ err error }

func (f failingGatewayPass) pass(context.Context) (int, error) { return 0, f.err }

func TestGatewayNotifyFailureLogsCause(t *testing.T) {
	t.Parallel()
	// covers: A7
	var out bytes.Buffer
	log := slog.New(slog.NewTextHandler(&out, nil))
	g := notifyingGaps{gateways: failingGatewayPass{err: errors.New("send: telegram answered 429")}, log: log}
	g.notifyGateways(t.Context())
	line := out.String()
	if !strings.Contains(line, "gateway notify failed") {
		t.Fatalf("no failure line: %q", line)
	}
	if !strings.Contains(line, "err=") || !strings.Contains(line, "429") {
		t.Fatalf("the failure line has no err field with the cause: %q", line)
	}
}
