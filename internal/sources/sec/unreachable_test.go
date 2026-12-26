package sec

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/sources"
)

// isUnreachable reports whether err says the source cannot be reached at all.
func isUnreachable(err error) bool {
	u, ok := errors.AsType[interface {
		error
		Unreachable() bool
	}](err)
	return ok && u.Unreachable()
}

// An outage of the source is told apart from the failure of one request.
func TestOutageIsUnreachable(t *testing.T) {
	t.Parallel()
	for status, want := range map[int]bool{429: true, 502: true, 503: true, 504: true, 500: false, 404: false} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
		t.Cleanup(srv.Close)
		src, err := New(sources.SECConfig{BaseURL: srv.URL, UserAgent: "test", Clock: clockwork.NewFakeClock()})
		if err != nil {
			t.Fatal(err)
		}
		_, err = src.Fetch(context.Background(), sources.FactPlan{Subjects: []string{"cik:0000000001"}, To: "2026-12-24"})
		if err == nil || isUnreachable(err) != want {
			t.Errorf("status %d: err %v, unreachable %v, want %v", status, err, isUnreachable(err), want)
		}
	}
}
