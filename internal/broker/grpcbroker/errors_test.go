package grpcbroker

import (
	"context"
	"errors"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/andrewrong/optdesk/internal/contracts"
)

func TestReconnectIsRetryable(t *testing.T) {
	t.Parallel()
	for _, msg := range []string{"session_reconnecting", "history_unavailable"} {
		err := wrapErr(context.Background(), "bars", status.Error(codes.Unavailable, msg))
		if err == nil || kindErr(t, err) != contracts.Retryable {
			t.Fatalf("%s: got %v", msg, err)
		}
	}
}

// An UNAVAILABLE answer says the source is disconnected: the work ledger counts no failure for it.
func TestUnavailableIsSourceDown(t *testing.T) {
	t.Parallel()
	for code, want := range map[codes.Code]bool{codes.Unavailable: true, codes.Internal: false, codes.InvalidArgument: false} {
		err := wrapErr(context.Background(), "bars", status.Error(code, "m"))
		down, ok := errors.AsType[interface {
			error
			SourceDown() bool
		}](err)
		if got := ok && down.SourceDown(); got != want {
			t.Errorf("%s: source down = %v, want %v", code, got, want)
		}
	}
}
