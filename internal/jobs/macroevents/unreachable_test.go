package macroevents

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// An outage of FRED is told apart from the failure of one request.
func TestOutageIsUnreachable(t *testing.T) {
	t.Parallel()
	for status, want := range map[int]bool{429: true, 503: true, 500: false, 400: false} {
		s := newRelease(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) })
		_, err := s.Dates(context.Background(), "10", "2026-12-24")
		u, ok := errors.AsType[interface {
			error
			Unreachable() bool
		}](err)
		if err == nil || (ok && u.Unreachable()) != want {
			t.Errorf("status %d: err %v, want unreachable %v", status, err, want)
		}
	}
}

// The result of a run says that FRED is down, so that its items are paused and keep their tries.
func TestOutageOfARunIsUnreachable(t *testing.T) {
	t.Parallel()
	// covers: A5
	for status, want := range map[int]bool{429: true, 503: true, 500: false, 400: false} {
		src := newRelease(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) })
		job, err := New(src, &fakeWriter{}, newClock())
		if err != nil {
			t.Fatal(err)
		}
		res := job.Run(context.Background(), "2026-12-24", []contracts.ExpectedKey{{SubjectKey: "cpi"}})
		u, ok := errors.AsType[interface {
			error
			Unreachable() bool
		}](res.Err)
		if res.Err == nil || (ok && u.Unreachable()) != want {
			t.Errorf("status %d: err %v, want unreachable %v", status, res.Err, want)
		}
	}
}
